#!/usr/bin/env node
// Peer-range guard: fails CI if any published lib's package.json declares a
// bare EXACT version (no ^/~/range operator) for a @sneat/* entry in
// peerDependencies or dependencies.
//
// Why this exists: an exact @sneat/* peer pin (e.g. "@sneat/extension-
// contactus-contract": "0.12.2" instead of "^0.12.2") forces a consumer
// whose installed version has drifted even one patch to get a SECOND copy
// installed by pnpm to satisfy the unmet peer. Two copies of the same
// package means two distinct InjectionToken objects, and Angular DI matches
// providers by object identity — so specs fail at runtime with "NG0201: No
// provider found for InjectionToken ...", while TypeScript stays green
// throughout because both copies are structurally identical.
//
// Usage:
//   node tools/peer-range-guard/check.mjs [libs-directory]
// `libs-directory` defaults to "libs" under this script's parent's parent
// (i.e. <working-directory>/libs). Scans every package.json found under it
// (node_modules and dist excluded) for peerDependencies/dependencies.
//
// Exit code: 1 if any bare-exact @sneat/* entry is found, 0 otherwise.

import { readFileSync, readdirSync, existsSync } from 'node:fs';
import { fileURLToPath } from 'node:url';
import path from 'node:path';

const here = path.dirname(fileURLToPath(import.meta.url));
const defaultLibsDir = path.resolve(here, '..', '..', 'libs');

const isBareExact = (v) => typeof v === 'string' && /^\d/.test(v);
const EXCLUDED = new Set(['node_modules', 'dist']);

function findPackageJsonFiles(root) {
  const results = [];
  function walk(dir) {
    let entries;
    try {
      entries = readdirSync(dir, { withFileTypes: true });
    } catch {
      return;
    }
    for (const entry of entries) {
      const full = path.join(dir, entry.name);
      if (entry.isDirectory()) {
        if (EXCLUDED.has(entry.name)) continue;
        walk(full);
      } else if (entry.isFile() && entry.name === 'package.json') {
        results.push(full);
      }
    }
  }
  walk(root);
  return results;
}

function main() {
  const libsDir = process.argv[2] ? path.resolve(process.argv[2]) : defaultLibsDir;
  if (!existsSync(libsDir)) {
    console.log(`peer-range-guard: ${libsDir} not found — trivial pass.`);
    return;
  }

  const violations = [];
  for (const pkgPath of findPackageJsonFiles(libsDir)) {
    let pkg;
    try {
      pkg = JSON.parse(readFileSync(pkgPath, 'utf8'));
    } catch {
      continue;
    }
    for (const field of ['peerDependencies', 'dependencies']) {
      const deps = pkg[field];
      if (!deps) continue;
      for (const [name, range] of Object.entries(deps)) {
        if (name.startsWith('@sneat/') && isBareExact(range)) {
          violations.push({ file: pkgPath, field, name, range });
        }
      }
    }
  }

  if (violations.length > 0) {
    console.error(
      `peer-range-guard: ${violations.length} exact @sneat/* peer/dependency pin(s) found — ` +
        'these must be caret ranges (e.g. "^0.27.6", not "0.27.6"), or a consumer whose ' +
        'installed version has drifted even one patch gets a second copy installed to satisfy ' +
        'the unmet peer (Angular NG0201 duplicate-DI-token errors).\n',
    );
    for (const v of violations) {
      console.error(`  ${v.file}: ${v.field}["${v.name}"] = "${v.range}" (missing ^)`);
    }
    process.exitCode = 1;
    return;
  }

  console.log('peer-range-guard: no exact @sneat/* peer/dependency pins found.');
}

main();
