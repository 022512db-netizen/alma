/**
 * The differential golden for the Go port of core-status.ts and the parts
 * of shared/lib/herdr/prompt.ts it reads screens with
 * (server-go/internal/herdr: coreturn.go, screenbox.go): every case in
 * testdata/coreturn-cases.json run through the TypeScript code, one JSON
 * line each. `HERDR_GOLDEN_UPDATE=1` writes coreturn-golden.jsonl; otherwise
 * the output must equal it. The Go test (TestCoreTurnGolden) compares its
 * own output to the same file, byte for byte.
 */
import fs from 'fs';
import os from 'os';
import path from 'path';
import { afterAll, describe, expect, it } from 'vitest';
import { blankHcNotes, inputBoxBelow, underInputBox } from '../../shared/lib/herdr/prompt';
import {
    agyAsks,
    agyTurn,
    claudeComposer,
    claudeTurn,
    codexTurn,
    composerHoldsPaste,
    pickerOpen,
    piTurn,
    piTurnRuns,
    showsChoice,
    tailLines,
    transcriptBusy,
    waitsOnPerson,
    type Turn,
} from './core-status';

const TESTDATA = path.join(__dirname, '..', '..', 'server-go', 'internal', 'herdr', 'testdata');
const GOLDEN = path.join(TESTDATA, 'coreturn-golden.jsonl');

interface Case {
    name: string;
    op: string;
    [k: string]: unknown;
}

function run(c: Case): unknown {
    const lines = c.lines as string[];
    const screen = c.screen as string;
    switch (c.op) {
        case 'claudeTurn':
            return claudeTurn(lines);
        case 'codexTurn':
            return codexTurn(lines);
        case 'piTurn':
            return piTurn(lines);
        case 'agyTurn':
            return agyTurn(lines);
        case 'agyAsks':
            return agyAsks(lines);
        case 'piTurnRuns':
            return piTurnRuns(c.turn as Turn | null, c.writtenAt as number, c.now as number);
        case 'transcriptBusy':
            return transcriptBusy(c.turn as Turn | null, c.writtenAt as number, c.now as number);
        case 'tailLines': {
            const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'coreturn-'));
            const file = path.join(dir, 'log.jsonl');
            if (c.content !== null) fs.writeFileSync(file, c.content as string);
            try {
                return tailLines(file, c.bytes as number);
            } finally {
                fs.rmSync(dir, { recursive: true, force: true });
            }
        }
        case 'pickerOpen':
            return pickerOpen(screen);
        case 'waitsOnPerson':
            return waitsOnPerson(screen);
        case 'showsChoice':
            return showsChoice(screen);
        case 'claudeComposer':
            return claudeComposer(screen);
        case 'composerHoldsPaste':
            return composerHoldsPaste(screen);
        case 'blankHcNotes':
            return blankHcNotes(lines);
        case 'underInputBox':
            return underInputBox(lines, c.h as number);
        case 'inputBoxBelow':
            return inputBoxBelow(lines, c.end as number);
    }
    throw new Error('unknown op ' + c.op);
}

describe('core-status golden', () => {
    const cases = JSON.parse(fs.readFileSync(path.join(TESTDATA, 'coreturn-cases.json'), 'utf8')) as Case[];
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
