/**
 * The differential golden for the Go port of core-source.ts's process, key
 * and layout rules (server-go/internal/herdr/coreproc.go): every case in
 * testdata/coreproc-cases.json run through the TypeScript code, one JSON
 * line each. `HERDR_GOLDEN_UPDATE=1` writes coreproc-golden.jsonl; otherwise
 * the output must equal it. The Go test (TestCoreProcGolden) compares its
 * own output to the same file, byte for byte.
 */
import fs from 'fs';
import path from 'path';
import { afterAll, describe, expect, it } from 'vitest';
import type { CoreTerminal, HerdrAppLayout } from './core-snapshot';
import { appCursorKeys, claudeArg, foldSameNamed, isClaudeCommand, isShell, parseEtime, parsePs, parseWindowsProcesses, rawKeys, windowsArgv } from './core-source';

const TESTDATA = path.join(__dirname, '..', '..', 'server-go', 'internal', 'herdr', 'testdata');
const GOLDEN = path.join(TESTDATA, 'coreproc-golden.jsonl');

interface Case {
    name: string;
    op: string;
    [k: string]: unknown;
}

function run(c: Case): unknown {
    switch (c.op) {
        case 'parseEtime':
            return parseEtime(c.raw as string);
        case 'parsePs':
            return [...parsePs(c.out as string, c.now as number).entries()];
        case 'windowsArgv':
            return windowsArgv(c.line as string);
        case 'parseWindowsProcesses':
            return [...parseWindowsProcesses(c.out as string).entries()];
        case 'isClaudeCommand':
            return isClaudeCommand(c.command as string, (c.argv as string[] | null) ?? undefined);
        case 'claudeArg':
            return claudeArg(c.command as string, c.flag as string);
        case 'isShell':
            return isShell((c.terminal as CoreTerminal | null) ?? undefined);
        case 'rawKeys':
            return rawKeys(c.keys, c.appCursor as boolean | undefined);
        case 'appCursorKeys':
            return appCursorKeys(c.redraw as string);
        case 'foldSameNamed':
            return foldSameNamed(c.spaces as Required<HerdrAppLayout>['spaces']);
    }
    throw new Error('unknown op ' + c.op);
}

describe('core-source process golden', () => {
    const cases = JSON.parse(fs.readFileSync(path.join(TESTDATA, 'coreproc-cases.json'), 'utf8')) as Case[];
    const lines: string[] = [];
    for (const c of cases) {
        it(c.name, () => {
            lines.push(JSON.stringify({ name: c.name, out: run(c) ?? null }));
        });
    }
    afterAll(() => {
        const text = lines.join('\n') + '\n';
        if (process.env.HERDR_GOLDEN_UPDATE === '1') fs.writeFileSync(GOLDEN, text);
        else expect(text).toBe(fs.readFileSync(GOLDEN, 'utf8'));
    });
});
