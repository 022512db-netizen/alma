// What the Herdr side reads off an agent's screen, and its lists. Ported from
// the iOS client's AgentScreenTests.

import { describe, expect, it } from 'vitest';
import { annotationDraft } from './annotate';
import { conversations } from './activity';
import {
    agentStatusLine,
    claudeSuggestion,
    commandShowsOnScreen,
    moving,
    paneOpensAsChat,
    parseChatItem,
    tabMoveOffset,
    type HerdrPane,
    type HerdrSnapshot,
} from './models';
import { isFreeText, isSameQuestion, moveKeys, parsePrompt, rowOfOption, stepsTo, type PendingPrompt } from './prompt';
import {
    ansiLines,
    cursorFrom,
    fittingRules,
    parseAnsi,
    reflow,
    rowKeys,
    screenBackground,
    stripAnsi,
    textWidth,
    trimTrailingBlankLines,
    withCursor,
} from './terminal';
import { nerdFallbacks, terminalFontStack } from './terminalFace';
import { agentsRoute, isAgentsPath, paneRoute } from './hooks';

const permission = `╭──────────────────────────────────────────────────────────╮
│ Bash command                                             │
│                                                          │
│   rm -rf build                                           │
│   Remove the build folder                                │
│                                                          │
│ Do you want to proceed?                                  │
│ ❯ 1. Yes                                                 │
│   2. Yes, and don't ask again for rm commands in ~/x     │
│   3. No, and tell Claude what to do differently (esc)    │
╰──────────────────────────────────────────────────────────╯`;

const parse = (s: string): PendingPrompt => {
    const p = parsePrompt(s);
    expect(p).not.toBeNull();
    return p!;
};

describe('parsePrompt', () => {
    it('reads a permission prompt', () => {
        const p = parse(permission);
        expect(p.question).toBe('Do you want to proceed?');
        expect(p.options.map(o => o.number)).toEqual(['1', '2', '3']);
        expect(p.options[1].label).toBe("Yes, and don't ask again for rm commands in ~/x");
        expect(p.cursor).toBe(0);
        expect(p.submit).toBeNull();
        expect(stepsTo(p, rowOfOption(p, 2))).toBe(2);
        expect(p.context).toEqual({ title: 'Bash command', detail: ['Remove the build folder'], command: 'rm -rf build', notes: [] });
    });

    it('reads the command above the question beside a side panel', () => {
        const screen = `✻ Waiting for 5 background agents to finish

──────────────────────────────────────────────────────────────│staged.
 Bash command · from the fork agent                           │Run \`git add\`
 Clone plugins repo and fetch PR heads                        │see counts.
╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌│
 │ cd ~/magpie-wt/ && git clone -q https://github.com/a/plug    │───────────
 │ plugins-rr && git log --oneline -1                           │ 167      }
╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌│ 168   return
 │ Dangerous rm operation not ruled out                         │ 169    }

 Do you want to proceed?                                      │ 170 -  var
 ❯ 1. Yes                                                     │ 170 +  var
   2. No                                                      │     +IP

 Esc to cancel · Tab to amend                                 │`;
        const p = parse(screen);
        expect(p.question).toBe('Do you want to proceed?');
        expect(p.options.map(o => o.label)).toEqual(['Yes', 'No']);
        expect(p.context).toEqual({
            title: 'Bash command · from the fork agent',
            detail: ['Clone plugins repo and fetch PR heads'],
            command: 'cd ~/magpie-wt/ && git clone -q https://github.com/a/plug plugins-rr && git log --oneline -1',
            notes: ['Dangerous rm operation not ruled out'],
        });
    });

    it('has no context without a panel', () => {
        expect(parse('Pick one\n❯ 1. Red\n  2. Blue').context).toBeNull();
    });

    it('puts the cursor where the marker is', () => {
        const p = parse(permission.replace('❯ 1. Yes ', '  1. Yes ').replace('  3. No,', '❯ 3. No,'));
        expect(p.cursor).toBe(2);
        expect(stepsTo(p, 0)).toBe(-2);
        expect(moveKeys(-2)).toEqual(['up', 'up']);
    });

    it('reads a multiple choice with a submit row', () => {
        const p = parse(` ☐ Features
Which features should ship?
❯ 1. [ ] Search
  2. [✔] Sync
  3. [ ] Type something
  Submit`);
        expect(p.question).toBe('Which features should ship?');
        expect(p.options.map(o => o.label)).toEqual(['Search', 'Sync', 'Type something']);
        expect(p.options.map(o => o.checked)).toEqual([false, true, false]);
        expect(p.submit).toEqual({ label: 'Submit', row: 3 });
        expect(isFreeText(p, 2)).toBe(true);
        expect(isFreeText(p, 0)).toBe(false);
    });

    it('cuts off the /diff panel beside a mostly empty screen', () => {
        const s = [
            '                                                            │1 file changed +1',
            '                                                            │',
            '                                                            │new.ts       (untracked)',
            '                                                            │──────────────────────',
            '                                                            │new.ts         [ ask ]',
            '                                                            │──────────────────────',
            '                                                            │New file not yet staged.',
            '                                                            │',
            '                                                            │',
            ' Do you want to proceed?                                    │',
            ' ❯ 1. Yes                                                   │bun',
            '   2. No                                                    │',
            '                                                            │',
            ' Esc to cancel                                              │',
            '                                                            │',
            '                                                            │',
            '                                                            │',
            '                                                            │',
        ].join('\n');
        const p = parsePrompt(s);
        expect(p?.question).toBe('Do you want to proceed?');
        expect(p?.options.map(o => o.label)).toEqual(['Yes', 'No']);
    });

    it('cuts off a side panel', () => {
        const p = parse(`Edit file                         │ src/a.ts
                                  │ - let a = 1
Do you want to make this edit?    │ + let a = 2
❯ 1. Yes                          │
  2. Yes, allow all edits         │ 3. not an option
  3. No                           │`);
        expect(p.question).toBe('Do you want to make this edit?');
        expect(p.options.map(o => o.label)).toEqual(['Yes', 'Yes, allow all edits', 'No']);
    });

    it("reads Claude's trust-this-folder screen, which Chat answers like any other question", () => {
        const p = parse(
            [
                ' Accessing workspace:',
                ' /work/app',
                ' Quick safety check: Is this a project you created or one you trust?',
                ' ❯ 1. Yes, I trust this folder',
                '   2. No, exit',
                ' Enter to confirm · Esc to cancel',
            ].join('\n')
        );
        expect(p.options.map(o => o.label)).toEqual(['Yes, I trust this folder', 'No, exit']);
        expect(p.cursor).toBe(0);
    });

    it('finds no prompt in plain output', () => {
        expect(parsePrompt('$ ls\nREADME.md\n1. only one item')).toBeNull();
    });
});

describe('isSameQuestion', () => {
    it('ignores the cursor', () => {
        const a = parse(permission);
        const b = parse(permission.replace('❯ 1. Yes ', '  1. Yes ').replace('  2. Yes,', '❯ 2. Yes,'));
        expect(a.cursor).not.toBe(b.cursor);
        expect(isSameQuestion(a, b)).toBe(true);
    });

    it('tells another question apart', () => {
        const a = parse(permission);
        expect(isSameQuestion(a, parse(permission.replace('rm commands', 'git commands')))).toBe(false);
        expect(isSameQuestion(a, parse(permission.replace('Do you want to proceed?', 'Do you want to create x?')))).toBe(false);
    });

    it('counts a ticked box as another state', () => {
        const screen = 'Pick\n❯ 1. [ ] A\n  2. [ ] B\n  Submit';
        expect(isSameQuestion(parse(screen), parse(screen.replace('[ ] A', '[✔] A')))).toBe(false);
    });
});

describe('claudeSuggestion', () => {
    it('reads dim text on an empty prompt', () => {
        expect(claudeSuggestion('some output\r\n────\r\n❯ \x1b[2mrun the tests\x1b[0m\r\n────\r\n')).toBe('run the tests');
    });

    it('takes typed text for no suggestion', () => {
        expect(claudeSuggestion('❯ hello there\r\n')).toBeNull();
    });

    it('needs a prompt line', () => {
        expect(claudeSuggestion('just output\n')).toBeNull();
    });
});

describe('moving', () => {
    const move = (id: string, offset: number, items: string[], group?: Set<string>) =>
        moving(
            id,
            offset,
            items,
            x => x,
            x => group?.has(x) ?? true
        );

    it('counts a move down before the removal', () => {
        expect(move('a', 3, ['a', 'b', 'c', 'd'])).toEqual(['b', 'c', 'a', 'd']);
        expect(move('a', 4, ['a', 'b', 'c', 'd'])).toEqual(['b', 'c', 'd', 'a']);
    });

    it('moves up', () => {
        expect(move('d', 0, ['a', 'b', 'c', 'd'])).toEqual(['d', 'a', 'b', 'c']);
    });

    it('moves only within the group', () => {
        expect(move('a3', 0, ['a1', 'b1', 'a2', 'b2', 'a3'], new Set(['a1', 'a2', 'a3']))).toEqual(['a3', 'b1', 'a1', 'b2', 'a2']);
    });

    it('leaves the list alone for an unknown id', () => {
        expect(move('z', 0, ['a', 'b'])).toEqual(['a', 'b']);
    });
});

describe('reflow', () => {
    it("joins a TUI's wrapped paragraph and wraps it at the new width", () => {
        const raw = '⏺ The quick brown fox jumps over the lazy\n  dog and keeps on running far away';
        expect(reflow(raw, 44, 80)).toBe('⏺ The quick brown fox jumps over the lazy dog and keeps on running far away');
        const narrow = reflow(raw, 44, 30).split('\n');
        expect(narrow.length).toBeGreaterThan(2);
        // Continuation lines hang under the text.
        expect(narrow.slice(1).every(l => l.startsWith('  '))).toBe(true);
    });

    it('keeps list items and blank lines apart', () => {
        const raw = '- one\n- two\n\nlast';
        expect(reflow(raw, 40, 80)).toBe(raw);
    });

    // Claude Code's /usage, as an 80-column pane draws it: a meter's empty part and a selected tab are spaces on a background.
    it('keeps meters and highlighted tabs whole, shrinking a meter to fit', () => {
        const bar = (full: number) => `   \x1b[38;5;153m\x1b[48;5;102m${'█'.repeat(full)}${' '.repeat(50 - full)}\x1b[39m\x1b[49m ${full * 2}% used`;
        const raw = [bar(5), '', bar(0), '', '   \x1b[1m\x1b[38;5;153mSettings\x1b[0m  Status  \x1b[1m\x1b[48;5;153m Usage \x1b[0m  Stats'].join('\n');
        const rows = reflow(raw, 80, 40).split('\n');
        const plain = rows.map(stripAnsi);
        expect(plain.every(r => textWidth(r) <= 40)).toBe(true);
        // Each meter stays on one row with its figure, as full as it was.
        expect(plain[0]).toMatch(/^ {3}█{3,4}\u00a0+ 10% used$/);
        expect(plain[2]).toMatch(/^ {3}\u00a0{8,} 0% used$/);
        expect(plain[4]).toContain('\u00a0Usage\u00a0');
    });
});

describe('agents routes', () => {
    it('round-trips a host and pane with odd characters', () => {
        const path = paneRoute('a/b', 'w1:p 2');
        expect(isAgentsPath(path)).toBe(true);
        expect(agentsRoute(path)).toEqual({ host: 'a/b', pane: 'w1:p 2' });
        expect(isAgentsPath('/agentsx')).toBe(false);
        expect(agentsRoute('/agents')).toBeNull();
    });
});

describe('conversations', () => {
    const pane = (id: string, workspaceID: string, agentStatus: HerdrPane['agentStatus']): HerdrPane => ({
        id,
        workspaceID,
        tabID: id,
        cwd: null,
        agent: 'claude',
        title: id,
        agentStatus,
        sessionAgent: null,
        sessionKind: null,
        sessionID: null,
    });
    const s: HerdrSnapshot = {
        version: null,
        workspaces: [
            { id: 'w1', label: 'one', tabCount: 2 },
            { id: 'w2', label: 'two', tabCount: 2 },
        ],
        tabs: [
            { id: 'c', workspaceID: 'w2', number: 1, label: 'c', agentStatus: 'idle' },
            { id: 'a', workspaceID: 'w1', number: 1, label: 'a', agentStatus: 'idle' },
            { id: 'd', workspaceID: 'w2', number: 2, label: 'd', agentStatus: 'blocked' },
            { id: 'b', workspaceID: 'w1', number: 2, label: 'b', agentStatus: 'working' },
        ],
        panes: [pane('a', 'w1', 'idle'), pane('b', 'w1', 'working'), pane('c', 'w2', 'idle'), pane('d', 'w2', 'blocked')],
    };
    const recent = { times: { a: 1, b: 2, c: 3, d: 4 }, seen: {}, baseline: 0 };

    it("keeps herdr's order whatever is working, asking or recent", () => {
        expect(conversations(s, recent, null).map(c => c.tab.id)).toEqual(['a', 'b', 'c', 'd']);
    });

    it('narrows to one project', () => {
        expect(conversations(s, recent, 'w2').map(c => c.tab.id)).toEqual(['c', 'd']);
    });
});

describe('annotationDraft', () => {
    it('lists labelled marks under the header, then the note', () => {
        const marks = [
            { index: 1, label: ' too tight ' },
            { index: 2, label: '' },
            { index: 21, label: 'misaligned' },
        ];
        expect(annotationDraft('Marks:', marks, ' fix both ')).toBe('Marks:\n① too tight\n21. misaligned\n\nfix both');
    });

    it('is only the note when no mark has words', () => {
        expect(annotationDraft('Marks:', [{ index: 1, label: ' ' }], 'look here')).toBe('look here');
        expect(annotationDraft('Marks:', [], '')).toBe('');
    });
});

describe('paneOpensAsChat', () => {
    const pane = (agent: string | null, session: Partial<HerdrPane> = {}): HerdrPane => ({
        id: 'p',
        workspaceID: 'w',
        tabID: 't',
        cwd: null,
        agent,
        title: 'p',
        agentStatus: 'idle',
        sessionAgent: null,
        sessionKind: null,
        sessionID: null,
        ...session,
    });

    it('opens a new agent as a chat before it has written a session', () => {
        expect(paneOpensAsChat(pane('pi'))).toBe(true);
        expect(paneOpensAsChat(pane('claude'))).toBe(true);
        expect(paneOpensAsChat(pane('codex'))).toBe(true);
    });

    it('opens a shell, or an agent with no transcript, as a screen', () => {
        expect(paneOpensAsChat(pane(null))).toBe(false);
        expect(paneOpensAsChat(pane('gemini'))).toBe(false);
        // A session of a kind there is no transcript for.
        expect(paneOpensAsChat(pane('claude', { sessionAgent: 'claude', sessionKind: 'path', sessionID: 'x' }))).toBe(false);
    });

    it('opens an agent with a transcript as a chat', () => {
        expect(paneOpensAsChat(pane('pi', { sessionAgent: 'pi', sessionKind: 'id', sessionID: 'x' }))).toBe(true);
    });

    it('sends pi and Codex slash commands to the screen, not paths', () => {
        expect(commandShowsOnScreen(pane('pi'), '/model')).toBe(true);
        expect(commandShowsOnScreen(pane('codex'), ' /review the diff')).toBe(true);
        expect(commandShowsOnScreen(pane('pi'), '/skill:brave-search')).toBe(true);
        expect(commandShowsOnScreen(pane('pi'), '/Users/me/shot.png what is this')).toBe(false);
        expect(commandShowsOnScreen(pane('pi'), 'run /model')).toBe(false);
        expect(commandShowsOnScreen(pane('claude'), '/model')).toBe(false);
    });
});

describe('tabMoveOffset', () => {
    const all = ['a', 'b', 'h', 'c', 'd'];
    // herdr applies the offset as moving() does; the shown order must come out.
    const lands = (moved: string, order: string[]) => {
        const offset = tabMoveOffset(all, moved, order);
        expect(offset).not.toBeNull();
        return moving(
            moved,
            offset!,
            all,
            t => t,
            () => true
        ).filter(t => order.includes(t));
    };

    it('puts a dragged tab where it was dropped, hidden tabs and all', () => {
        expect(lands('a', ['b', 'c', 'a', 'd'])).toEqual(['b', 'c', 'a', 'd']);
        expect(lands('d', ['d', 'a', 'b', 'c'])).toEqual(['d', 'a', 'b', 'c']);
        expect(lands('a', ['b', 'c', 'd', 'a'])).toEqual(['b', 'c', 'd', 'a']);
        expect(lands('c', ['a', 'c', 'b', 'd'])).toEqual(['a', 'c', 'b', 'd']);
    });

    it('asks for nothing when the tab is back where it was', () => {
        expect(tabMoveOffset(all, 'b', ['a', 'b', 'c', 'd'])).toBeNull();
        expect(tabMoveOffset(all, 'x', ['a', 'b'])).toBeNull();
    });
});

describe('agentStatusLine', () => {
    it('drops box drawing that shares the spinner row', () => {
        const screen = '✻ Onioning… (22s · ↓ 767 tokens)      ╭──────────\n\n────\n❯ \n────';
        expect(agentStatusLine(screen)).toEqual({ text: 'Onioning…', elapsedMs: 22_000, live: true });
        expect(agentStatusLine('✻ Onioning… (22s · ↓ 767 tokens) ────────\n\n────\n❯ \n────')?.text).toBe('Onioning…');
    });

    it('drops cells of earlier frames left on the spinner row', () => {
        const screen = '✻ Whatchamacalliting… (4s · ↓ 145 tokens)                    22985   else {\n\n────\n❯ \n────';
        expect(agentStatusLine(screen)).toEqual({ text: 'Whatchamacalliting…', elapsedMs: 4_000, live: true });
        expect(agentStatusLine('✻ Waiting for 3 background agents to finish      if (x) {\n\n────\n❯ \n────')?.text).toBe(
            'Waiting for 3 background agents to finish'
        );
        expect(agentStatusLine('· Beaming… (3m 12s · ↓ 911 tok       foo()\n\n────\n❯ \n────')).toEqual({
            text: 'Beaming…',
            elapsedMs: 192_000,
            live: true,
        });
    });

    it('reads compaction, which leaves no transcript item', () => {
        const screen = '❯ B这界面是啥?\n\n✳ Compacting conversation… (40s · ↓ 2.6k tokens)\n\n────────\n❯ \n────────\n  Opus 5.5 │ magpie (main*)\n';
        expect(agentStatusLine(screen)).toEqual({ text: 'Compacting conversation…', elapsedMs: 40_000, live: true });
    });

    it('reads the spinner beside the side panel, cut off when narrow', () => {
        const screen =
            '· Beaming… (3m 12s · ↓ 911 tok     │6 files changed\n  ⎿  Tip: run /remote-control       │x\n\n─────────│────\n❯               │…builder.yml';
        expect(agentStatusLine(screen)).toEqual({ text: 'Beaming…', elapsedMs: 192_000, live: true });
    });

    it('reads waiting on agents with text in the box', () => {
        expect(agentStatusLine('Next scan.\r\n\r\n* Waiting for 3 background agents to finish\r\n\r\n────\r\n❯ 继续\r\n────')).toEqual({
            text: 'Waiting for 3 background agents to finish',
            elapsedMs: null,
            live: false,
        });
    });

    it('reads Codex only from its interruptible line', () => {
        expect(agentStatusLine('• Ran ls\n\n• Working (12s • esc to interrupt)\n\n› Ask Codex')?.text).toBe('Working');
        expect(agentStatusLine('• Ran ls\n\n› Ask Codex')).toBeNull();
    });

    it('reads hooks before compaction, before herdr calls the pane working', () => {
        expect(agentStatusLine('✻ Running PreCompact hooks… (running PreCompact hook · 0s)\n\n────\n❯ \n────')?.live).toBe(true);
    });

    it("tells a finished turn's summary from a running spinner", () => {
        expect(agentStatusLine('✻ Sautéed for 2s · done 11:01 PM\n\n────\n❯ \n────')?.live).toBe(false);
    });

    it('is null when output, not a spinner, sits above the box', () => {
        expect(agentStatusLine('Done.\n\n────\n❯ \n────')).toBeNull();
    });
});

describe('parseChatItem', () => {
    it("keeps a teammate message's sender and summary", () => {
        const item = parseChatItem({ id: 'u1', kind: 'teammate', from: 'audit-security', summary: 'Audit done', text: 'Report sent.' });
        expect(item).toMatchObject({ kind: 'teammate', from: 'audit-security', summary: 'Audit done', text: 'Report sent.' });
        expect(parseChatItem({ id: 'u2', kind: 'user', text: 'hi' })).toMatchObject({ from: null, summary: null });
    });
});

describe('the terminal cursor', () => {
    const cursorCell = (raw: string) => {
        const lines = ansiLines(raw);
        for (let row = 0; row < lines.length; row++) {
            let col = 0;
            for (const s of lines[row]) {
                if (s.style.cursor) return { row, col, text: s.text };
                col += textWidth(s.text);
            }
        }
        return null;
    };

    it('marks the cell it is on, colors kept', () => {
        const raw = withCursor('\x1b[32m$ ls\x1b[0m\nab', 0, 2);
        expect(cursorCell(raw)).toEqual({ row: 0, col: 2, text: 'l' });
        expect(parseAnsi(raw).find(s => s.style.cursor)?.style.fg).toBeTruthy();
        expect(stripAnsi(raw)).toBe('$ ls\nab');
    });

    it('sits on a blank past the end of the row, or below the last row', () => {
        expect(cursorCell(withCursor('$ ', 0, 2))).toEqual({ row: 0, col: 2, text: ' ' });
        expect(cursorCell(withCursor('ab', 0, 5))).toEqual({ row: 0, col: 5, text: ' ' });
        expect(cursorCell(withCursor('ab', 2, 0))).toEqual({ row: 2, col: 0, text: ' ' });
        // Trimming the blank rows below keeps the cursor's.
        expect(cursorCell(trimTrailingBlankLines(withCursor('ab\n\n', 1, 0)))).toEqual({ row: 1, col: 0, text: ' ' });
    });

    it('counts a wide character as two cells', () => {
        expect(cursorCell(withCursor('中文x', 0, 4))).toEqual({ row: 0, col: 4, text: 'x' });
        expect(cursorCell(withCursor('中文x', 0, 3))).toEqual({ row: 0, col: 2, text: '文' });
    });

    it('goes along with its cell when the screen is laid out again', () => {
        const line = 'word '.repeat(20).trimEnd();
        const raw = withCursor(line, 0, 98);
        const out = reflow(raw, 100, 30);
        const at = cursorCell(out);
        expect(at?.text).toBe('d');
        expect(stripAnsi(out).replace(/\n/g, ' ')).toBe(line);
        // A blank under the cursor is not a trailing space to trim.
        expect(cursorCell(reflow(withCursor('> ', 0, 2), 100, 30))).toEqual({ row: 0, col: 2, text: ' ' });
        expect(cursorCell(fittingRules(withCursor('──────────', 0, 1), 5))?.text).toBe('─');
    });

    it('reads a cursor a screen push carries', () => {
        expect(cursorFrom({ row: 3, col: 4, visible: false })).toEqual({ row: 3, col: 4, visible: false });
        expect(cursorFrom({ row: 3, col: 4 })).toEqual({ row: 3, col: 4, visible: true });
        expect(cursorFrom(undefined)).toBeNull();
        expect(cursorFrom({ row: -1, col: 0 })).toBeNull();
    });
});

describe('the terminal face', () => {
    it('falls back on installed Nerd Fonts, monospaced first', () => {
        const installed = ['Arial', 'JetBrainsMono Nerd Font', 'JetBrainsMono Nerd Font Mono', 'Hack NF', 'Menlo', 'Symbols Nerd Font Mono'];
        expect(nerdFallbacks(installed)).toEqual(['Symbols Nerd Font Mono', 'JetBrainsMono Nerd Font Mono', 'Hack NF', 'JetBrainsMono Nerd Font']);
    });

    it('puts the family set for terminals first and monospace last', () => {
        const stack = terminalFontStack('"Fira Code", monospace', ['FiraCode Nerd Font Mono']);
        expect(stack.startsWith('"Fira Code", "FiraCode Nerd Font Mono", "Symbols Nerd Font Mono", "Symbols Nerd Font"')).toBe(true);
        expect(stack.endsWith('monospace')).toBe(true);
        expect(stack.match(/monospace/g)).toHaveLength(2); // ui-monospace and monospace
        expect(terminalFontStack('', []).startsWith('Menlo, Monaco, "Courier New"')).toBe(true);
    });
});

describe('rowKeys', () => {
    const keys = (raw: string) => rowKeys(ansiLines(raw)).map(r => r.key);

    it('keys a row by what it draws, so a screen scrolled by a line keeps its rows', () => {
        const before = keys('one\n\x1b[31mtwo\x1b[0m\nthree');
        const after = keys('\x1b[31mtwo\x1b[0m\nthree\nfour');
        expect(after.slice(0, 2)).toEqual(before.slice(1));
    });

    it('tells rows drawn alike apart, and the same text in another color', () => {
        const k = keys('a\n\n\na\n\x1b[32ma\x1b[0m');
        expect(new Set(k).size).toBe(k.length);
    });

    it('changes the key of a row only when the row changes', () => {
        const a = keys('header\nstreaming tex\nfooter');
        const b = keys('header\nstreaming text\nfooter');
        expect(b[0]).toBe(a[0]);
        expect(b[1]).not.toBe(a[1]);
        expect(b[2]).toBe(a[2]);
    });

    it('moves the cursor row to a new key', () => {
        const at = (col: number) => keys(withCursor('$ ls\nok', 0, col));
        expect(at(2)[0]).not.toBe(at(3)[0]);
        expect(at(2)[1]).toBe(at(3)[1]);
    });
});

describe('screenBackground', () => {
    const E = '\x1b';
    it('finds the color a full-screen app paints, which a screen read leaves only behind the text', () => {
        const row = (t: string) => `${E}[48;2;20;20;20m  ${t}${E}[0m`;
        const got = screenBackground(ansiLines([row('~/projects'), row('你好'), '', row('Thought for 0.3s'), row('Worked')].join('\n')));
        expect(got).toEqual({ background: 'rgb(20 20 20)', color: 'rgb(230 230 230)' });
    });
    it("leaves a plain shell, and a few highlighted rows, on the view's own background", () => {
        expect(screenBackground(ansiLines('$ ls\na b c\n$ '))).toBeUndefined();
        expect(screenBackground(ansiLines(`$ git status\n${E}[41mhighlight${E}[0m\nfile1\nfile2\n$ `))).toBeUndefined();
    });
});
