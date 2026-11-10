import { ViteUserConfig } from 'vitest/config';
import angular from '@analogjs/vite-plugin-angular';
import { join } from 'path';

export interface BaseViteConfigOptions {
  dirname: string;
  name: string;
  reportsDirectory?: string;
}

export function createBaseViteConfig(
  options: BaseViteConfigOptions,
): ViteUserConfig {
  const { dirname, name, reportsDirectory } = options;

  // Better way to calculate relative path to root based on distance from root
  const rootPath = process.cwd();
  const relativeToRoot = join(
    dirname,
    Array(dirname.replace(rootPath, '').split('/').filter(Boolean).length)
      .fill('..')
      .join('/'),
    'node_modules/.vite',
    dirname.replace(rootPath, ''),
  );
  const coverageDir = join(
    dirname,
    Array(dirname.replace(rootPath, '').split('/').filter(Boolean).length)
      .fill('..')
      .join('/'),
    'coverage',
    dirname.replace(rootPath, ''),
  );

  return {
    root: dirname,
    cacheDir: relativeToRoot,
    resolve: {
      dedupe: [
        '@angular/core',
        '@angular/common',
        '@angular/common/http',
        '@angular/platform-browser',
        '@angular/platform-browser-dynamic',
        '@angular/router',
        '@angular/cdk',
        '@angular/material',
        'rxjs',
      ],
      alias: [
        {
          find: '@sneat/extension-calendarius-ui',
          replacement: join(rootPath, 'libs/extensions/calendarius/ui/src/index.ts'),
        },
        {
          find: '@sneat/extension-calendarius',
          replacement: join(rootPath, 'libs/extensions/calendarius/runtime/src/index.ts'),
        },
        //				{
        //					find: '@ionic/core/components',
        //					replacement: '@ionic/core/components/index.js',
        //				},
      ],
    },
    plugins: [
      angular({
        // AOT (jit: false) so that precompiled Angular packages consumed from
        // npm (e.g. @sneat/extension-(?:contactus|calendarius)-*, shipped as ɵɵngDeclare partial
        // declarations) are linked consistently with workspace source libs.
        // Under jit: true their factory defs clash with analog-JIT base classes
        // ("Cannot set property ɵfac which has only a getter").
        jit: false,
        tsconfig: './tsconfig.spec.json',
      }),
    ],
    test: {
      name,
      watch: false,
      globals: true,
      // Vitest 4 runs vmThreads without per-file isolation. Angular TestBed
      // and per-file `vi.mock()` state require the standard isolated pool.
      pool: 'threads',
      environment: 'happy-dom',
      include: ['src/**/*.spec.ts'],
      setupFiles: [join(dirname, 'src/test-setup.ts')],
      reporters: ['default'],
      // Suppress console traces to avoid verbose debug output in CI logs
      printConsoleTrace: false,
      coverage: {
        enabled: true,
        reportsDirectory: reportsDirectory || coverageDir,
        provider: 'v8' as const,
        reporter: ['text', 'json', 'json-summary', 'html', 'lcov'],
        all: true,
        include: ['src/**/*.ts'],
        exclude: [
          'src/**/*.spec.ts',
          'src/**/test-setup.ts',
          'src/**/*.stories.ts',
          'src/**/index.ts',
        ],
        // Coverage thresholds set to (min across all projects - 1%) as of Feb 2026
        // Worst: scrumspace/dailyscrum (lines: 19.57%, stmts: 20.52%, funcs: 10%)
        //        debtus/shared & logist-app (branches: 0%)
        // TODO: Gradually increase these thresholds as test coverage improves
        // Target: lines: 35%, functions: 35%, branches: 30%, statements: 35%
        thresholds: {
          lines: 18,
          statements: 19,
          branches: 0,
          functions: 9,
        },
      },
      server: {
        deps: {
          inline: [
            '@ionic/angular',
            /@angular\//,
            /@stencil\//,
            /tslib/,
            // Published @sneat Angular packages use extensionless secondary
            // ESM imports. Keep the complete package graph inside Vite so its
            // resolver adds the .js extension instead of delegating to Node.
            /@sneat\//,
          ],
        },
      },
    },
  } as ViteUserConfig;
}
