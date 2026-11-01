import { describe, expect, it } from 'vitest';
import fs from 'fs';
import path from 'path';
import { cellWidth, renderRepaint } from './core-screen';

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
