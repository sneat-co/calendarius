// Place the app shell in the landing `dist/` to produce the single distribution
// Cloudflare static assets serve (no Worker script).
//
// The root-mounted app owns `dist/index.html`: it is the SPA shell that
// assets.not_found_handling "single-page-application" serves (200, URL kept) for
// every path without a file, so no route list is needed. Until the real app
// build lands here, the shell is the "coming soon" placeholder at
// app-shell/index.html. The landing home Astro wrote as `dist/index.html`
// moves to `dist/landing.html`, and public/_redirects rewrites exactly `/` to
// `/landing`.
//
// Run AFTER `astro build` (writes dist/).
import { cp, readFile, rename } from 'node:fs/promises';

const SHELL = './app-shell/index.html';
const DIST = './dist';

// Assemble exactly once per astro build: a second run would move the app shell
// over the landing home.
let home;
try {
  home = await readFile(`${DIST}/index.html`, 'utf8');
} catch {
  throw new Error(
    `Landing home not found at ${DIST}/index.html — run astro build first.`,
  );
}
if (home === (await readFile(SHELL, 'utf8'))) {
  throw new Error(
    `${DIST}/index.html is already the app shell — rerun astro build first.`,
  );
}

// `landing.html` is served at `/landing` (html_handling), the `/` rewrite target
// in public/_redirects; its canonical URL stays `/`.
await rename(`${DIST}/index.html`, `${DIST}/landing.html`);
await cp(SHELL, `${DIST}/index.html`, { force: true });

console.log(
  'Placed app shell (dist/index.html); landing home is dist/landing.html.',
);
