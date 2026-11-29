// The real panes in desktop-native/internal/herdr/testdata/permission-screens (see its README), read as the Go
// client reads them (prompt_screens_test.go).
import { readFileSync } from 'node:fs';
import { join } from 'node:path';
import { describe, expect, it } from 'vitest';
import { parsePrompt, type PendingPrompt, type PromptContext } from './prompt';
import { stripAnsi } from './terminal';

const dir = join(__dirname, '../../../desktop-native/internal/herdr/testdata/permission-screens');
const fixture = (name: string) => readFileSync(join(dir, name), 'utf8');
const command = (name: string) => fixture(name).replace(/\n$/, '');

function parsed(screen: string): [PendingPrompt, PromptContext] {
    const p = parsePrompt(stripAnsi(screen));
    expect(p?.context).toBeTruthy();
    return [p!, p!.context!];
}

/** The command on screen is the end of the whole one, row for row, and holds at least `min` rows. */
function endsLike(got: string, whole: string, min: number) {
    const g = got.split('\n');
    const w = whole.split('\n').map(l => l.replace(/ +$/, ''));
    expect(g.length).toBeGreaterThanOrEqual(min);
    expect(g.length).toBeLessThanOrEqual(w.length);
    const tail = w.slice(w.length - g.length);
    // The first row on screen may be the end of a row the terminal wrapped.
    expect(tail[0].endsWith(g[0])).toBe(true);
    expect(g.slice(1)).toEqual(tail.slice(1));
}

const tip = 'Tip: auto mode handles these prompts for you — choose "switch to auto mode" below';

describe('permission screens', () => {
    it('reads a command taller than the pane, its title off the top (2026-11-30 report)', () => {
        const [p, ctx] = parsed(fixture('screenshot-2026-11-30-112x33.txt'));
        expect(p.question).toBe('Do you want to proceed?');
        expect(p.options.map(o => o.label)).toEqual(['Yes', 'No']);
        expect(ctx.clipped).toBe(true);
        expect(ctx.title).toBe('');
        expect(ctx.raw).toBeUndefined();
        endsLike(ctx.command!, command('heredoc.command'), 20);
        expect(ctx.command).toContain(`grep -n "^  const draw = () => {" internal/gui/assets/app.js | awk -F: '$1>11700'`);
        expect(ctx.command).toContain('    const mt = pick.modelPicker && modelTag(tagFor(o.ref, o.tag));');
        expect(ctx.notes).toEqual([
            "Claude Code can't be sure it read this command the way the shell will, so it can't rule out a dangerous removal. Read the command, and don't go ahead if you can't tell what it does.",
        ]);
        expect(p.hints).toBe('Esc to cancel · Tab to amend · ctrl+x ctrl+k twice to stop background agents');
    });

    it('rejoins words cut at a narrow edge', () => {
        const [p, ctx] = parsed(fixture('long-narrow-50x30.ansi'));
        expect(p.options).toHaveLength(4);
        expect(ctx.clipped).toBe(true);
        for (const w of [
            'a-very-long-directory-name/with/many/nested/levels/and/a/file-name-that-goes-on.txt',
            "'s/说明/描述/g'",
            'rm -f /tmp/claude-501/long-out.tsv',
        ])
            expect(ctx.command).toContain(w);
        endsLike(ctx.command!, command('long.command').replaceAll('\t', ' '), 3);
        expect(ctx.notes).toEqual(['sed command contains operations that require explicit approval (e.g., write commands, execute commands)']);
        expect(p.hints).toBe('Esc to cancel · Tab to amend');
    });

    it.each(['heredoc-full-120x75.txt', 'heredoc-full-120x75.ansi'])('reads the whole panel, its rule far above (%s)', name => {
        const [p, ctx] = parsed(fixture(name));
        expect(ctx.clipped).toBeUndefined();
        expect(ctx.title).toBe('Bash command');
        expect(ctx.command).toBe(command('heredoc.command'));
        expect(ctx.detail).toEqual([tip, 'Run the cmd.txt script verbatim']);
        expect(ctx.notes).toEqual(['This command requires approval']);
        expect(p.options).toHaveLength(4);
        expect(p.hints).toBe('Esc to cancel · Tab to amend');
    });

    it('reads an overflowing panel', () => {
        const [p, ctx] = parsed(fixture('heredoc-overflow-112x33.txt'));
        expect(ctx.clipped).toBe(true);
        expect(p.options).toHaveLength(4);
        endsLike(ctx.command!, command('heredoc.command'), 20);
        expect(ctx.notes).toEqual(['This command requires approval']);
    });

    it('reads Chinese wrapped in a narrow pane', () => {
        const [p, ctx] = parsed(fixture('cjk-narrow-56x30.txt'));
        expect(ctx.clipped).toBeUndefined();
        expect(ctx.title).toBe('Bash command');
        expect(ctx.command).toBe(command('cjk.command'));
        expect(ctx.detail).toEqual([tip, 'Run the narrow.txt command verbatim']);
        expect(ctx.notes).toEqual(['This command requires approval']);
        expect(p.options[1].label).toBe('Yes, and don’t ask again for: printf *');
    });

    it('reads a quoted note', () => {
        const [, ctx] = parsed(fixture('rm-note-100x40.ansi'));
        expect(ctx.title).toBe('Bash command');
        expect(ctx.detail).toEqual(['Run the rm.txt command verbatim']);
        expect(ctx.command).toBe('d=$(mktemp -d /tmp/claude-501/prx.XXXX); cat > "$d/a.txt" <<EOF\nx ${HOME%/*} $(echo \'"\';)\nEOF\nrm -rf "$d"/${X:-a}.txt "$d"');
        expect(ctx.notes).toEqual([
            'Dangerous rm operation on possibly-empty variable path: "$d"/${X:-a}.txt in `rm -rf "$d"/${X:-a}.txt "$d"` (use a literal path: this check cannot verify part of this target)',
        ]);
    });

    it('keeps rows that read as no panel as the screen has them', () => {
        let [, ctx] = parsed(
            '──────────────────────────────\n Quick safety check: do you trust\n this folder?\n\n   Security guide\n\n Trust it?\n ❯ 1. Yes\n   2. No',
        );
        expect(ctx.raw).toBe('Quick safety check: do you trust\nthis folder?\n\n  Security guide');
        expect(ctx.command).toBeNull();
        [, ctx] = parsed('──────────────────────────────\n │ quoted first\n   odd   layout\n\n Do you want to proceed?\n ❯ 1. Yes\n   2. No');
        expect(ctx.raw).toBe('│ quoted first\n  odd   layout');
        expect(parsePrompt('Pick one\n❯ 1. Red\n  2. Blue')!.context).toBeNull();
    });
});
