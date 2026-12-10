import fs from 'fs';
import path from 'path';
import { describe, expect, it } from 'vitest';
import { inputBoxShows, parsePrompt } from './prompt';

// Real agy screens, shared with every client (see its README).
const AGY = path.join(__dirname, '..', '..', '..', 'desktop-native', 'internal', 'herdr', 'testdata', 'agy-screens');
const agy = (name: string) => fs.readFileSync(path.join(AGY, name), 'utf8');

describe('a numbered list the agent wrote is no question', () => {
    // X: @Orz_C, 2026-12-08: idle agy's answer ended in "1. … 2. …" and the
    // phone showed the two items as choices to pick.
    it('reads no choice in idle agy whose answer ends in a numbered list', () => {
        for (const name of ['report-2026-12-08-idle-list.txt', 'idle-list.txt']) {
            expect(parsePrompt(agy(name)), name).toBeNull();
            expect(inputBoxShows(agy(name)), name).toBe(true);
        }
    });

    it('still reads agy approval and its question', () => {
        const approval = parsePrompt(agy('approval.txt'));
        expect(approval?.question).toBe('Run this command?');
        expect(approval?.options.map(o => o.label)).toEqual([
            'Yes, run command',
            "Yes, and always allow in this conversation for commands that start with 'date +%s > stamp.txt'",
            "Yes, and always allow for commands that start with 'date +%s > stamp.txt' (Persist to settings.json)",
            'No, cancel',
        ]);
        expect(approval?.cursor).toBe(0);
        const question = parsePrompt(agy('question.txt'));
        expect(question?.question).toBe('Question 1/1: Do you prefer red or blue?');
        expect(question?.options.map(o => o.label)).toEqual(['Red', 'Blue', 'Write-in...']);
        expect(question?.cursor).toBe(0);
        for (const name of ['approval.txt', 'question.txt']) expect(inputBoxShows(agy(name)), name).toBe(false);
    });

    // X: @_Orion0o, 2026-12-10: a subagent's call waits in agy's approval panel over the input box; the box
    // under it read as agy finished, and the push said so.
    it('reads no input box under agy\'s approval panel for a subagent', () => {
        expect(inputBoxShows(agy('subagent-approval.txt'))).toBe(false);
        expect(inputBoxShows(agy('file-permission.txt'))).toBe(false);
        const quoted = ['┃ ctrl+k approve · alt+j manage', 'that is what it said.', '─'.repeat(20), '> ', '─'.repeat(20), '? for shortcuts'].join('\n');
        expect(inputBoxShows(quoted)).toBe(true);
    });

    it('reads a list above an input box as the transcript, a cursor on it or not', () => {
        // A message sent as a list sits under a rule with a ">" before it, like a cursor.
        const screen = ['> 1. fix the build', '  2. ship it', '', '● Done.', '', '─'.repeat(40), '> ', '─'.repeat(40), '? for shortcuts'].join('\n');
        expect(parsePrompt(screen)).toBeNull();
    });

    it('wants a menu’s marks on a list with text under it', () => {
        const prose = ['Steps:', '1. Build', '2. Test', '', 'Both pass on CI.', '› Write tests for @filename', '  ⏎ send'].join('\n');
        expect(parsePrompt(prose)).toBeNull();
        // At the bottom of the screen, where the input box was, it stands.
        expect(parsePrompt(['Pick one:', '1. Build', '2. Test'].join('\n'))?.options).toHaveLength(2);
        // Its keys under it.
        expect(parsePrompt(['Pick one:', '1. Build', '2. Test', '', 'Note.', 'Enter to select · Esc to cancel'].join('\n'))?.options).toHaveLength(2);
    });
});
