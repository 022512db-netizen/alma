import { describe, expect, it } from 'vitest';

import { deduplicateLines, filterLines, groupByKey, rtkCompress, truncateLine } from './rtkCompressor';

// ---------------------------------------------------------------------------
// Shared utilities
// ---------------------------------------------------------------------------

describe('deduplicateLines', () => {
    it('collapses consecutive duplicate lines above threshold', () => {
        const input = ['a', 'b', 'b', 'b', 'b', 'c'].join('\n');
        const result = deduplicateLines(input, 3);
        expect(result).toContain('b (×4)');
        expect(result.split('\n').length).toBe(3); // a, b (×4), c
    });

    it('preserves lines below threshold', () => {
        const input = ['a', 'b', 'b', 'c'].join('\n');
        expect(deduplicateLines(input, 3)).toBe(input);
    });
});

describe('filterLines', () => {
    it('removes lines matching patterns', () => {
        const input = 'keep\nnpm warn foo\nkeep2\n';
        const result = filterLines(input, [/^npm warn/i]);
        expect(result).not.toContain('npm warn');
        expect(result).toContain('keep');
        expect(result).toContain('keep2');
    });
});

describe('groupByKey', () => {
    it('groups lines and respects limits', () => {
        const lines = Array.from({ length: 25 }, (_, i) => `file${i % 3}:match${i}`);
        const result = groupByKey(lines, l => l.split(':')[0], { maxPerGroup: 3, maxGroups: 2 });
        expect(result).toContain('file0');
        expect(result).toContain('... and 1 more groups');
    });
});

describe('truncateLine', () => {
    it('truncates long lines', () => {
        const long = 'x'.repeat(300);
        const result = truncateLine(long, 200);
        expect(result.length).toBe(200);
        expect(result).toMatch(/\.\.\.$/);
    });

    it('preserves short lines', () => {
        expect(truncateLine('short', 200)).toBe('short');
    });
});

// ---------------------------------------------------------------------------
// rtkCompress — integration
// ---------------------------------------------------------------------------

describe('rtkCompress', () => {
    it('short-circuits for small outputs', () => {
        const result = rtkCompress('git status', 'on branch main', '');
        expect(result.stdout).toBe('on branch main');
    });

    // ---- git status ----
    it('compresses git status with many files', () => {
        const lines = [
            'On branch main',
            'Your branch is up to date.',
            ...Array.from({ length: 30 }, (_, i) => `?? newfile-with-long-name-${i}.ts`),
            ...Array.from({ length: 20 }, (_, i) => `M  modified-with-long-name-${i}.ts`),
        ];
        const result = rtkCompress('git status', lines.join('\n'), '');
        expect(result.stdout).toContain('On branch main');
        expect(result.stdout).toContain('... and');
        expect(result.stdout.split('\n').length).toBeLessThan(lines.length);
    });

    // ---- git diff ----
    it('truncates large hunks in git diff', () => {
        const hunkLines = Array.from({ length: 60 }, (_, i) => `+added line ${i}`);
        const diff = ['diff --git a/file.ts b/file.ts', 'index abc..def 100644', '--- a/file.ts', '+++ b/file.ts', '@@ -1,5 +1,65 @@', ...hunkLines].join('\n');

        const result = rtkCompress('git diff', diff, '');
        expect(result.stdout).toContain('hunk truncated');
        expect(result.stdout.split('\n').length).toBeLessThan(hunkLines.length);
    });

    // ---- git log ----
    it('limits git log entries', () => {
        const entries = Array.from({ length: 80 }, (_, i) => `commit ${'a'.repeat(40)}\nAuthor: dev\nDate: 2024-01-01\n\n    message ${i}\n`);
        const result = rtkCompress('git log', entries.join('\n'), '');
        expect(result.stdout).toContain('showing first 50');
    });

    // ---- npm ----
    it('strips npm noise', () => {
        const output = [
            ...Array.from({ length: 30 }, (_, i) => `npm warn deprecated package${i}@1.0.0`),
            'npm notice some notice text here',
            'npm http GET https://registry.npmjs.org/foo',
            'added 150 packages in 3s',
            'actual output line',
        ].join('\n');

        const result = rtkCompress('npm install', output, '');
        expect(result.stdout).not.toContain('npm warn');
        expect(result.stdout).not.toContain('npm notice');
        expect(result.stdout).toContain('added 150 packages');
    });

    // ---- tsc ----
    it('groups TypeScript errors by file', () => {
        const errors = Array.from(
            { length: 15 },
            (_, i) => `src/file${i % 3}.ts(${i + 1},5): error TS2345: Argument of type 'string' is not assignable to parameter of type 'number'`
        );
        const output = errors.join('\n') + '\nFound 15 errors.';

        const result = rtkCompress('tsc --noEmit', output, '');
        expect(result.stdout).toContain('TypeScript: 15 error(s)');
        expect(result.stdout).toContain('Found 15 errors');
        expect(result.stdout).toContain('src/file0.ts');
    });

    // ---- test runners ----
    it('collapses passed tests and keeps failures', () => {
        const output = [
            ...Array.from({ length: 30 }, (_, i) => `PASS src/module${i}.test.ts`),
            'FAIL src/broken.test.ts',
            '  ● should work',
            '    Expected: true',
            '    Received: false',
            'Tests: 30 passed, 1 failed, 31 total',
        ].join('\n');

        const result = rtkCompress('vitest run', output, '');
        expect(result.stdout).toContain('30 test(s) passed');
        expect(result.stdout).toContain('Failed tests');
        expect(result.stdout).toContain('Expected: true');
        expect(result.stdout).toContain('Tests: 30 passed');
    });

    // ---- eslint ----
    it('summarizes eslint output by rule', () => {
        const lines = [
            ...Array.from({ length: 20 }, (_, i) => [
                `/src/file${i}.ts`,
                `  ${i + 1}:5  error  Unexpected variable  no-unused-vars`,
                `  ${i + 2}:1  error  Unexpected console  no-console`,
            ]).flat(),
            '',
            '✖ 40 problems (40 errors, 0 warnings)',
        ];

        const result = rtkCompress('eslint .', lines.join('\n'), '');
        expect(result.stdout).toContain('40 problems');
        expect(result.stdout).toContain('no-unused-vars');
        expect(result.stdout).toContain('Top rules');
    });

    // ---- grep / rg ----
    it('groups grep output by file with limits', () => {
        const lines = Array.from({ length: 200 }, (_, i) => `src/file${i % 5}.ts:${i}:const x = ${i}`);

        const result = rtkCompress('rg "const"', lines.join('\n'), '');
        expect(result.stdout.split('\n').length).toBeLessThan(200);
    });

    // ---- find / fd ----
    it('filters noise directories from find output', () => {
        const lines = [
            ...Array.from({ length: 30 }, (_, i) => `./src/components/module${i}/index.ts`),
            './node_modules/foo/bar.js',
            './node_modules/baz/qux.js',
            './.git/objects/abc',
        ].join('\n');

        const result = rtkCompress('find . -name "*.ts"', lines, '');
        expect(result.stdout).not.toContain('node_modules/foo');
        expect(result.stdout).not.toContain('.git/objects');
        expect(result.stdout).toContain('noise entries filtered');
    });

    // ---- ls ----
    it('filters noise entries from long ls output', () => {
        const entries = [...Array.from({ length: 60 }, (_, i) => `some-long-filename-${i}.ts`), 'node_modules', '.git', '.DS_Store'];

        const result = rtkCompress('ls -la', entries.join('\n'), '');
        expect(result.stdout).not.toContain('node_modules');
        expect(result.stdout).not.toContain('.DS_Store');
        expect(result.stdout).toContain('some-long-filename-0.ts');
    });

    // ---- cargo ----
    it('hides Compiling lines from cargo build', () => {
        const lines = [...Array.from({ length: 50 }, (_, i) => `   Compiling dep${i} v0.1.0`), 'error[E0308]: mismatched types', '  --> src/main.rs:5:10'].join(
            '\n'
        );

        const result = rtkCompress('cargo build', lines, '');
        expect(result.stdout).toContain('50 compile/download lines hidden');
        expect(result.stdout).toContain('error[E0308]');
        expect(result.stdout).not.toContain('Compiling dep0');
    });

    // ---- fallback ----
    it('deduplicates and filters noise in unknown commands', () => {
        const lines = [
            'output line 1',
            'output line 2',
            ...Array.from({ length: 60 }, () => 'repeated line content here'),
            'Debugger attached.',
            'output line 3',
        ].join('\n');

        const result = rtkCompress('some-unknown-tool', lines, '');
        expect(result.stdout).toContain('repeated line content here (×60)');
        expect(result.stdout).not.toContain('Debugger attached');
    });

    // ---- content detection for npm run ----
    it('detects TypeScript errors in npm run output', () => {
        const output = [
            '> tsc --noEmit',
            '',
            ...Array.from({ length: 15 }, (_, i) => `src/index.ts(${i + 10},5): error TS2345: Argument of type 'string' is not assignable to param`),
            'Found 15 errors.',
        ].join('\n');

        const result = rtkCompress('npm run typecheck', output, '');
        expect(result.stdout).toContain('TypeScript: 15 error(s)');
    });

    it('detects test output in pnpm run', () => {
        const output = [
            '> vitest run',
            '',
            ...Array.from({ length: 35 }, (_, i) => `PASS src/components/module${i}/index.test.ts`),
            'FAIL src/broken.test.ts',
            '  Expected true got false',
            'Tests: 35 passed, 1 failed',
        ].join('\n');

        const result = rtkCompress('pnpm run test', output, '');
        expect(result.stdout).toContain('35 test(s) passed');
        expect(result.stdout).toContain('Failed tests');
    });

    // ---- npx / pnpm exec wrappers ----
    it('resolves npx wrapper to underlying tool', () => {
        const errors = Array.from({ length: 15 }, (_, i) => `src/file.ts(${i + 1},1): error TS2345: Argument of type 'string' is not assignable to param`).join(
            '\n'
        );

        const result = rtkCompress('npx tsc --noEmit', errors + '\nFound 15 errors.', '');
        expect(result.stdout).toContain('TypeScript: 15 error(s)');
    });

    // ---- pipe chain ----
    it('uses the last segment of a pipe chain', () => {
        const output = Array.from({ length: 100 }, (_, i) => `src/file${i % 5}.ts:${i}:match`).join('\n');
        const result = rtkCompress('cat files.txt | rg "match"', output, '');
        // Should use grep handler
        expect(result.stdout.split('\n').length).toBeLessThan(100);
    });
});
