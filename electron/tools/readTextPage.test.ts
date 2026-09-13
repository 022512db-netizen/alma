import { describe, expect, it } from 'vitest';
import { MAX_TEXT_READ_BYTES, readTextPage } from './readTextPage';

describe('Read text pagination without skipped bytes', () => {
    it.each(['\n', '\r\n'])('reconstructs every original line across the byte ceiling with %j', separator => {
        const lines = Array.from({ length: 80 }, (_, index) => `${index}:` + '中文🧪'.repeat(130));
        const text = lines.join(separator);
        const recovered: string[] = [];
        let offset = 1;
        for (let page = 0; page < 10; page++) {
            const { content } = readTextPage(text, offset, 2000);
            const marker = content.indexOf('\n\n[Showing lines');
            const source = marker < 0 ? content : content.slice(0, marker);
            expect(Buffer.byteLength(source)).toBeLessThanOrEqual(MAX_TEXT_READ_BYTES);
            expect(source).not.toContain('\uFFFD');
            recovered.push(...source.split('\n'));
            if (marker < 0) break;
            const next = Number(content.match(/Use offset=(\d+) to continue/)![1]);
            expect(next).toBe(offset + source.split('\n').length);
            expect(next).toBeGreaterThan(offset);
            offset = next;
        }
        expect(recovered).toEqual(lines);
    });
    it('does not discard the selected oversized line or falsely claim EOF', () => {
        const text = 'small prefix\n' + '大'.repeat(MAX_TEXT_READ_BYTES) + '\nimportant tail';
        expect(readTextPage(text).content).toContain('Use offset=2 to continue');
        const blocked = readTextPage(text, 2).content;
        expect(blocked).toContain('Line 2 exceeds');
        expect(blocked).toContain('NOT end of file');
        expect(blocked).not.toContain('offset=3');
        expect(readTextPage(text, 3).content).toBe('important tail');
    });
    it('keeps exact-byte boundary, empty lines, final newline and beyond-EOF behavior', () => {
        const line = 'x'.repeat(MAX_TEXT_READ_BYTES);
        expect(readTextPage(line).content).toBe(line);
        expect(readTextPage('a\n\nb\n', 1, 2).content).toBe('a\n\n\n[Showing lines 1-2 of 4. Use offset=3 to continue.]');
        expect(readTextPage('a\n\nb\n', 3).content).toBe('b\n');
        expect(readTextPage('a', 100).content).toBe('');
        expect(readTextPage('a', 0).content).toBe('a');
    });
    it('counts hashline formatting bytes and preserves original line numbers on continuation', () => {
        const text = ['a'.repeat(MAX_TEXT_READ_BYTES - 12), 'tail'].join('\n');
        const format = (line: string, number: number) => `${number}#HASH:${line}`;
        expect(readTextPage(text, 1, 2000, format).content).toContain('Use offset=2 to continue');
        expect(readTextPage(text, 2, 2000, format).content).toBe('2#HASH:tail');
    });
});
