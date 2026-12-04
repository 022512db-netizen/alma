import { describe, expect, it } from 'vitest';
import fs from 'fs';
import path from 'path';
import { cellWidth, renderRepaint, renderRepaintScreen } from './core-screen';

describe('renderRepaint', () => {
    it('keeps colors and drops every other sequence', () => {
        const data =
            '\x18\x1b[!p\x1b[?1049h\x1b[?25l\x1b[H\x1b[2J' +
            '\x1b[1m\x1b[38;2;255;0;0mred\x1b[0m plain\r\n' +
            '\x1b[48;5;236m bg \x1b[m\r\n' +
            '\x1b[2;8H\x1b[>4;2m\x1b[=5;1u\x1b(B\x1b]2;title\x1b\\\x1b]7501;state=idle:app=claude-code\x1b\\';
        expect(renderRepaint(data, 40)).toBe('\x1b[0;1;38;2;255;0;0mred\x1b[0m plain\n\x1b[0;48;5;236m bg \x1b[0m\n');
    });

    it('treats 0 inside an extended color as a value, not a reset', () => {
        expect(renderRepaint('\x1b[1;38;2;0;0;0;48;5;0mx', 10)).toBe('\x1b[0;1;38;2;0;0;0;48;5;0mx\x1b[0m');
        expect(renderRepaint('\x1b[1m\x1b[0;32mx', 10)).toBe('\x1b[0;32mx\x1b[0m');
        expect(renderRepaint('\x1b[1m\x1b[;32mx', 10)).toBe('\x1b[0;32mx\x1b[0m');
    });

    it('puts wide characters and joined marks in their cells', () => {
        expect(renderRepaint('中文ab', 10)).toBe('中文ab');
        // Cursor moves count cells: a wide character takes two.
        expect(renderRepaint('中文\x1b[1;5Hx', 10)).toBe('中文x');
        expect(renderRepaint('👍🏽 é', 10)).toBe('👍🏽 é'.normalize('NFD'));
        expect(cellWidth('中'.codePointAt(0)!)).toBe(2);
        expect(cellWidth(0x0301)).toBe(0);
        expect(cellWidth('a'.codePointAt(0)!)).toBe(1);
    });

    it('wraps at the last column only when another character comes', () => {
        expect(renderRepaint('abcd', 4)).toBe('abcd');
        expect(renderRepaint('abcde', 4)).toBe('abcd\ne');
        expect(renderRepaint('abc中', 4)).toBe('abc\n中');
    });

    it('erases as the program asks', () => {
        expect(renderRepaint('hello\x1b[1;3H\x1b[K', 10)).toBe('he');
        expect(renderRepaint('hello\x1b[1;3H\x1b[1K', 10)).toBe('   lo');
        expect(renderRepaint('hello\x1b[1;2H\x1b[2X', 10)).toBe('h  lo');
        expect(renderRepaint('a\r\nb\r\nc\x1b[2;1H\x1b[J', 10)).toBe('a\n');
    });

    it('keeps history above the screen, or only the screen when asked', () => {
        const data = 'one\r\ntwo\r\nthree\r\nfour';
        expect(renderRepaint(data, 10)).toBe('one\ntwo\nthree\nfour');
        expect(renderRepaint(data, 10, 2)).toBe('three\nfour');
    });

    it('keeps the history an attach scrolls above the screen before clearing it (Discord: tangcuyu)', () => {
        // hc 0.1.22's redraw with history: the history, newlines to scroll it
        // off a 3-row screen, then home, clear and the screen itself.
        const data =
            '\x18\x1b[!p\x1b[H\x1b[2J' +
            '\x1b[31mh1\x1b[0m\r\n\x1b[32mh2\x1b[0m\r\n\n\n' +
            '\x1b[H\x1b[2J\x1b[H\x1b[33ms1\x1b[0m\r\n\x1b[34ms2\x1b[0m\r\n\x1b[35ms3\x1b[0m\x1b[3;1H';
        const all = renderRepaintScreen(data, 20, undefined, 3);
        expect(all.text).toBe(['\x1b[0;31mh1\x1b[0m', '\x1b[0;32mh2\x1b[0m', '\x1b[0;33ms1\x1b[0m', '\x1b[0;34ms2\x1b[0m', '\x1b[0;35ms3\x1b[0m'].join('\n'));
        expect(all.cursor).toEqual({ row: 4, col: 0, visible: true });
        // Moves stay on the screen: up stops at its top, down at its bottom.
        expect(renderRepaint('h\r\na\r\nb\r\nc\x1b[9Ax\x1b[9By', 10, undefined, 3)).toBe('h\nax\nb\nc y');
        // A full-screen app's screen has no history; leaving it, the shell's is back.
        expect(renderRepaint('h\r\na\r\nb\r\nc\x1b[?1049h\x1b[Happ\x1b[?1049l', 10, undefined, 3)).toBe('h\na\nb\nc');
    });

    it("draws a full-screen app on a screen of its own, not over the shell's", () => {
        // The main screen comes first in a redraw, then the alternate one.
        const shell = '\x1b[48;5;236m~/workspace/projects/magpie on main ⇣5759\x1b[0m\r\n$ claude\r\n';
        const app = '\x1b[?1049h\x1b[!p\x1b[H⏺ hi\r\n\r\n❯ ';
        expect(renderRepaint(shell + app, 60, 4)).toBe('⏺ hi\n\n❯');
        expect(renderRepaintScreen(shell + app, 60, 4).cursor).toEqual({ row: 2, col: 2, visible: true });
        // Leaving it brings the shell back, cursor and all.
        expect(renderRepaint(shell + app + '\x1b[?1049lok', 60)).toBe('\x1b[0;48;5;236m~/workspace/projects/magpie on main ⇣5759\x1b[0m\n$ claude\nok');
    });

    it('handles tabs, backspace and relative moves', () => {
        expect(renderRepaint('a\tb', 20)).toBe('a       b');
        expect(renderRepaint('ab\bc', 10)).toBe('ac');
        expect(renderRepaint('x\x1b[3Cy\x1b[2Dz', 10)).toBe('x  zy');
        expect(renderRepaint('a\x1b[2Bb\x1b[1Ac', 10)).toBe('a\n  c\n b');
    });
});

describe('renderRepaint on hc 0.1.16 redraws captured on Windows', () => {
    const dir = path.join(__dirname, '__fixtures__', 'hc-windows');
    // eslint-disable-next-line no-control-regex
    const strip = (s: string) => s.replace(/\x1b\[[0-9;]*m/g, '');
    const rows = (s: string) =>
        s
            .split('\n')
            .map(l => l.replace(/\s+$/, ''))
            .join('\n')
            .replace(/\n+$/, '');
    for (const name of ['shell', 'claude', 'claude2']) {
        it(`draws the same characters hc's own text read gives (${name})`, () => {
            const f = JSON.parse(fs.readFileSync(path.join(dir, `${name}.json`), 'utf8')) as { cols: number; rows: number; repaint: string; text: string };
            const out = renderRepaint(f.repaint, f.cols, f.rows);
            expect(rows(strip(out))).toBe(rows(f.text));
            // Colors survive: every row hc drew in color comes out in color.
            // eslint-disable-next-line no-control-regex
            expect(out).toMatch(/\x1b\[0;[0-9;]*38;[25];/);
        });
    }
});

describe('renderRepaintScreen', () => {
    it('says when a full-screen app has the alternate screen', () => {
        expect(renderRepaintScreen('$ omp\r\n\x1b[?1049h\x1b[H omp view', 40, 4).alt).toBe(true);
        expect(renderRepaintScreen('$ omp\r\n\x1b[?1049h\x1b[H omp\x1b[?1049l$ ', 40, 4).alt).toBe(false);
        expect(renderRepaintScreen('$ ls', 40, 4).alt).toBe(false);
    });

    it('leaves the cursor where the redraw puts it, shown after a soft reset', () => {
        const r = renderRepaintScreen('\x1b[!p\x1b[H\x1b[2J$ ls\r\nfile\r\n$ \x1b[3;3H', 40, 24);
        expect(r.text).toBe('$ ls\nfile\n$');
        expect(r.cursor).toEqual({ row: 2, col: 2, visible: true });
    });

    it('follows CSI ? 25 l/h, and save and restore', () => {
        expect(renderRepaintScreen('\x1b[!p\x1b[?25lab', 10).cursor).toEqual({ row: 0, col: 2, visible: false });
        expect(renderRepaintScreen('\x1b[?25l\x1b[?25hab', 10).cursor?.visible).toBe(true);
        expect(renderRepaintScreen('ab\x1b7\r\ncd\x1b8', 10).cursor).toEqual({ row: 0, col: 2, visible: true });
        expect(renderRepaintScreen('ab\x1b[s\r\ncd\x1b[u', 10).cursor).toEqual({ row: 0, col: 2, visible: true });
    });

    it('counts the row from the top of the rows kept', () => {
        const r = renderRepaintScreen('1\r\n2\r\n3\r\n4', 10, 2);
        expect(r.text).toBe('3\n4');
        expect(r.cursor).toEqual({ row: 1, col: 1, visible: true });
    });

    it('finds the cursor on hc redraws captured on Windows', () => {
        const dir = path.join(__dirname, '__fixtures__', 'hc-windows');
        const read = (name: string) => JSON.parse(fs.readFileSync(path.join(dir, `${name}.json`), 'utf8')) as { cols: number; rows: number; repaint: string };
        const shell = read('shell');
        expect(renderRepaintScreen(shell.repaint, shell.cols, shell.rows).cursor).toEqual({ row: 63, col: 37, visible: true });
        // Claude Code on Windows hides the terminal's cursor and draws its own.
        const claude = read('claude');
        expect(renderRepaintScreen(claude.repaint, claude.cols, claude.rows).cursor).toEqual({ row: 87, col: 1, visible: false });
    });
});

describe('the mouse reports a redraw turns on', () => {
    it('reads the tracking mode and the SGR encoding', () => {
        expect(renderRepaintScreen('\x1b[?1002h\x1b[?1006hhi', 20, 3).mouse).toEqual({ tracking: 'drag', sgr: true });
        expect(renderRepaintScreen('\x1b[?1000;1006h', 20, 3).mouse).toEqual({ tracking: 'press', sgr: true });
        expect(renderRepaintScreen('\x1b[?1003h', 20, 3).mouse).toEqual({ tracking: 'any', sgr: false });
    });
    it('a redraw that turns them off first, then on, leaves them on; off is off', () => {
        expect(renderRepaintScreen('\x1b[?9l\x1b[?1000l\x1b[?1002l\x1b[?1003l\x1b[?1002h', 20, 3).mouse?.tracking).toBe('drag');
        expect(renderRepaintScreen('\x1b[?1002h\x1b[?1002l', 20, 3).mouse).toBeNull();
        expect(renderRepaintScreen('plain', 20, 3).mouse).toBeNull();
    });
    it('the cursor is still read from a list of modes', () => {
        expect(renderRepaintScreen('\x1b[?25;1000l', 20, 3).cursor?.visible).toBe(false);
    });
});

describe('renderRepaint on a full-screen app over a shell (hc 0.1.22)', () => {
    // Captured from herdr-core 0.1.22 on macOS: a shell's powerline prompts,
    // then an app on the alternate screen with rows shorter than them. The
    // reference is herdr-core's own read of the same terminal.
    it("draws the same characters hc's own text read gives", () => {
        const f = JSON.parse(fs.readFileSync(path.join(__dirname, '__fixtures__', 'hc-altscreen', 'claude-over-prompts.json'), 'utf8')) as {
            cols: number;
            rows: number;
            repaint: string;
            text: string;
        };
        // eslint-disable-next-line no-control-regex
        const strip = (s: string) => s.replace(/\x1b\[[0-9;]*m/g, '');
        const rows = (s: string) =>
            s
                .split('\n')
                .map(l => l.replace(/\s+$/, ''))
                .join('\n')
                .replace(/\n+$/, '');
        const out = renderRepaintScreen(f.repaint, f.cols, f.rows);
        expect(rows(strip(out.text))).toBe(rows(f.text));
        expect(out.text).not.toContain('5759');
        expect(out.cursor).toEqual({ row: 10, col: 2, visible: true });
    });
});
