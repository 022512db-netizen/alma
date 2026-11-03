import fs from 'fs';
import os from 'os';
import path from 'path';
import { describe, expect, it } from 'vitest';
import { claudeTurn, codexTurn, piTurn, tailLines, waitsOnPerson } from './core-status';

const j = (...lines: object[]) => lines.map(l => JSON.stringify(l));
const assistant = (stop_reason: string | null, ...content: object[]) => ({ type: 'assistant', message: { role: 'assistant', stop_reason, content } });
const user = (content: unknown, extra: object = {}) => ({ type: 'user', message: { role: 'user', content }, ...extra });

describe('claudeTurn', () => {
    it('reads where the turn is', () => {
        expect(claudeTurn([])).toBeNull();
        expect(claudeTurn(j(user('fix it')))).toEqual({ state: 'working', toolPending: false });
        expect(claudeTurn(j(user('fix it'), assistant('tool_use', { type: 'tool_use', name: 'Bash' })))).toEqual({ state: 'working', toolPending: true });
        expect(claudeTurn(j(user('fix it'), assistant('end_turn', { type: 'thinking' }, { type: 'text', text: 'Fixed.' })))).toEqual({
            state: 'done',
            toolPending: false,
        });
        expect(claudeTurn(j(user('fix it'), assistant('end_turn', { type: 'thinking' })))).toEqual({ state: 'working', toolPending: false });
        expect(claudeTurn(j(assistant('end_turn', { type: 'text', text: 'x' }), { type: 'system', subtype: 'turn_duration' }))).toEqual({
            state: 'done',
            toolPending: false,
        });
    });

    it('knows a question waits on the person until its answer comes', () => {
        const ask = assistant('tool_use', { type: 'text', text: 'One question.' }, { type: 'tool_use', name: 'AskUserQuestion', id: 'q1' });
        expect(claudeTurn(j(user('design it'), ask))).toEqual({ state: 'working', toolPending: true, asks: true });
        expect(claudeTurn(j(user('design it'), ask, user([{ type: 'tool_result', tool_use_id: 'q1', content: 'Dark' }])))?.asks).toBeUndefined();
    });

    it('ends the turn on an interruption, and skips notes and side agents', () => {
        expect(claudeTurn(j(user('fix it'), user([{ type: 'text', text: '[Request interrupted by user for tool use]' }])))?.state).toBe('done');
        expect(claudeTurn(j({ type: 'system', subtype: 'turn_duration' }, user('<local-command-stdout>', { isMeta: true })))?.state).toBe('done');
        expect(claudeTurn(j({ type: 'system', subtype: 'turn_duration' }, { ...user('sub task'), isSidechain: true }))?.state).toBe('done');
        expect(claudeTurn(['not json', ...j({ type: 'system', subtype: 'stop_hook_summary' }), '{"cut'])?.state).toBe('done');
    });
});

describe('codexTurn', () => {
    const ev = (type: string) => ({ type: 'event_msg', payload: { type } });
    const item = (type: string) => ({ type: 'response_item', payload: { type } });
    it('reads where the turn is', () => {
        expect(codexTurn(j(item('message')))).toBeNull();
        expect(codexTurn(j(ev('task_started'), item('message')))).toEqual({ state: 'working', toolPending: false });
        expect(codexTurn(j(ev('task_started'), item('function_call')))).toEqual({ state: 'working', toolPending: true });
        expect(codexTurn(j(ev('task_started'), item('function_call'), item('function_call_output')))).toEqual({ state: 'working', toolPending: false });
        expect(codexTurn(j(ev('task_started'), item('message'), ev('task_complete')))?.state).toBe('done');
        expect(codexTurn(j(ev('task_started'), item('function_call'), ev('turn_aborted')))?.state).toBe('done');
    });
});

describe('piTurn', () => {
    const m = (role: string, stopReason?: string) => ({ type: 'message', message: { role, stopReason } });
    it('reads where the turn is', () => {
        expect(piTurn(j({ type: 'session' }))).toBeNull();
        expect(piTurn(j(m('user')))).toEqual({ state: 'working', toolPending: false });
        expect(piTurn(j(m('user'), m('assistant', 'toolUse')))).toEqual({ state: 'working', toolPending: true });
        expect(piTurn(j(m('user'), m('assistant', 'toolUse'), m('toolResult')))).toEqual({ state: 'working', toolPending: false });
        for (const r of ['stop', 'aborted', 'error', 'length']) expect(piTurn(j(m('user'), m('assistant', r)))?.state).toBe('done');
    });
});

describe('tailLines', () => {
    it('keeps whole lines from the end', () => {
        const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'tail-'));
        try {
            const f = path.join(dir, 't.jsonl');
            fs.writeFileSync(f, 'aaaa\nbbbb\n\ncccc\n');
            expect(tailLines(f)).toEqual(['aaaa', 'bbbb', 'cccc']);
            expect(tailLines(f, 8)).toEqual(['cccc']);
            expect(tailLines(path.join(dir, 'missing'))).toEqual([]);
        } finally {
            fs.rmSync(dir, { recursive: true, force: true });
        }
    });
});

describe('waitsOnPerson', () => {
    it("sees Claude Code's permission prompt", () => {
        const screen = [
            '╭──────────────────────────────────────────╮',
            '│ Bash command                             │',
            '│   rm -rf build                           │',
            '│ Do you want to proceed?                  │',
            '│ ❯ 1. Yes                                 │',
            "│   2. Yes, and don't ask again            │",
            '│   3. No, and tell Claude what to do      │',
            '╰──────────────────────────────────────────╯',
            '',
        ].join('\n');
        expect(waitsOnPerson(screen)).toBe(true);
    });

    it("sees Codex's approval prompt", () => {
        const screen = [
            '  Would you like to run the following command?',
            '  $ cargo test',
            '› 1. Yes, proceed (y)',
            "  2. Yes, and don't ask again for this command (a)",
            '  3. No, and tell Codex what to do differently (esc)',
        ].join('\n');
        expect(waitsOnPerson(screen)).toBe(true);
    });

    it('is not fooled by a numbered list or an old prompt scrolled away', () => {
        expect(waitsOnPerson('Steps:\n1. Build it\n2. Test it\n> ')).toBe(false);
        expect(waitsOnPerson('1. Yes\n2. No')).toBe(true);
        const old = ['❯ 1. Yes', '  2. No', ...Array.from({ length: 40 }, (_, i) => `line ${i}`)].join('\n');
        expect(waitsOnPerson(old)).toBe(false);
    });
});
