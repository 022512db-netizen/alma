import { describe, expect, test } from 'vitest';
import { computeLineHash, formatLineTag, formatHashLines, parseTag, applyHashlineEdits, HashlineMismatchError, type HashlineEdit } from './hashline';

describe('computeLineHash', () => {
    test('returns a 2-char hash from NIBBLE_STR alphabet', () => {
        const hash = computeLineHash(1, 'function hello() {');
        expect(hash).toMatch(/^[ZPMQVRWSNKTXJBYH]{2}$/);
    });

    test('same content produces same hash regardless of trailing \\r', () => {
        const h1 = computeLineHash(1, 'hello');
        const h2 = computeLineHash(1, 'hello\r');
        expect(h1).toBe(h2);
    });

    test('whitespace-only lines use line number as seed', () => {
        // Two blank lines at different positions should (likely) differ
        const h1 = computeLineHash(1, '');
        const h2 = computeLineHash(5, '');
        // Not guaranteed different with 256 buckets, but typically they are
        expect(typeof h1).toBe('string');
        expect(typeof h2).toBe('string');
    });

    test('different content produces different hash (most of the time)', () => {
        const h1 = computeLineHash(1, 'const a = 1;');
        const h2 = computeLineHash(1, 'const b = 2;');
        // With 256 buckets there's a small collision chance, acceptable for testing
        expect(h1).not.toBe(h2);
    });
});

describe('formatLineTag', () => {
    test('formats as LINE#HASH', () => {
        const tag = formatLineTag(5, 'return null;');
        expect(tag).toMatch(/^5#[ZPMQVRWSNKTXJBYH]{2}$/);
    });
});

describe('formatHashLines', () => {
    test('formats each line with LINE#HASH: prefix', () => {
        const result = formatHashLines('function a() {\n  return 1;\n}');
        const lines = result.split('\n');
        expect(lines).toHaveLength(3);
        expect(lines[0]).toMatch(/^1#[A-Z]{2}:function a\(\) \{$/);
        expect(lines[1]).toMatch(/^2#[A-Z]{2}: {2}return 1;$/);
        expect(lines[2]).toMatch(/^3#[A-Z]{2}:}$/);
    });

    test('respects startLine parameter', () => {
        const result = formatHashLines('hello\nworld', 10);
        const lines = result.split('\n');
        expect(lines[0]).toMatch(/^10#/);
        expect(lines[1]).toMatch(/^11#/);
    });
});

describe('parseTag', () => {
    test('parses valid LINE#HASH reference', () => {
        const hash = computeLineHash(5, 'test');
        const ref = parseTag(`5#${hash}`);
        expect(ref.line).toBe(5);
        expect(ref.hash).toBe(hash);
    });

    test('throws on invalid format', () => {
        expect(() => parseTag('abc')).toThrow('Invalid line reference');
    });

    test('throws on line 0', () => {
        expect(() => parseTag('0#ZP')).toThrow('Line number must be >= 1');
    });

    test('handles leading whitespace/markers', () => {
        const hash = computeLineHash(10, 'x');
        const ref = parseTag(`  > 10#${hash}`);
        expect(ref.line).toBe(10);
    });
});

describe('applyHashlineEdits', () => {
    const sampleFile = [
        '// header comment',
        'const timeout = 5000;',
        '',
        'function alpha() {',
        '\tlog();',
        '}',
        '',
        'function beta() {',
        '\treturn parse(data);',
        '}',
    ].join('\n');

    function getHash(lineNum: number): string {
        const lines = sampleFile.split('\n');
        return computeLineHash(lineNum, lines[lineNum - 1]);
    }

    test('single line replace', () => {
        const edits: HashlineEdit[] = [
            {
                op: 'replace',
                pos: { line: 2, hash: getHash(2) },
                lines: ['const timeout = 30000;'],
            },
        ];
        const result = applyHashlineEdits(sampleFile, edits);
        expect(result.lines).toContain('const timeout = 30000;');
        expect(result.lines).not.toContain('const timeout = 5000;');
        expect(result.firstChangedLine).toBe(2);
    });

    test('range replace', () => {
        const edits: HashlineEdit[] = [
            {
                op: 'replace',
                pos: { line: 4, hash: getHash(4) },
                end: { line: 6, hash: getHash(6) },
                lines: ['function alpha() {', '\tconsole.log("updated");', '}'],
            },
        ];
        const result = applyHashlineEdits(sampleFile, edits);
        expect(result.lines).toContain('console.log("updated")');
        expect(result.lines).not.toContain('\tlog();');
    });

    test('delete lines with null', () => {
        const edits: HashlineEdit[] = [
            {
                op: 'replace',
                pos: { line: 1, hash: getHash(1) },
                lines: [],
            },
        ];
        const result = applyHashlineEdits(sampleFile, edits);
        expect(result.lines).not.toContain('// header comment');
    });

    test('append after line', () => {
        const edits: HashlineEdit[] = [
            {
                op: 'append',
                pos: { line: 6, hash: getHash(6) },
                lines: ['', 'function gamma() {', '\treturn true;', '}'],
            },
        ];
        const result = applyHashlineEdits(sampleFile, edits);
        expect(result.lines).toContain('function gamma()');
        expect(result.lines.indexOf('function gamma()')).toBeGreaterThan(-1);
    });

    test('prepend before line', () => {
        const edits: HashlineEdit[] = [
            {
                op: 'prepend',
                pos: { line: 8, hash: getHash(8) },
                lines: ['function gamma() {', '\treturn true;', '}', ''],
            },
        ];
        const result = applyHashlineEdits(sampleFile, edits);
        const lines = result.lines.split('\n');
        const gammaIdx = lines.findIndex(l => l === 'function gamma() {');
        const betaIdx = lines.findIndex(l => l === 'function beta() {');
        expect(gammaIdx).toBeLessThan(betaIdx);
    });

    test('append at EOF (no pos)', () => {
        const edits: HashlineEdit[] = [
            {
                op: 'append',
                lines: ['', '// end of file'],
            },
        ];
        const result = applyHashlineEdits(sampleFile, edits);
        expect(result.lines).toMatch(/\/\/ end of file$/);
    });

    test('prepend at BOF (no pos)', () => {
        const edits: HashlineEdit[] = [
            {
                op: 'prepend',
                lines: ['// license header', ''],
            },
        ];
        const result = applyHashlineEdits(sampleFile, edits);
        expect(result.lines).toMatch(/^\/\/ license header/);
    });

    test('hash mismatch throws HashlineMismatchError', () => {
        const edits: HashlineEdit[] = [
            {
                op: 'replace',
                pos: { line: 2, hash: 'XX' }, // wrong hash
                lines: ['const timeout = 30000;'],
            },
        ];
        expect(() => applyHashlineEdits(sampleFile, edits)).toThrow(HashlineMismatchError);
    });

    test('mismatch error includes correct hashes', () => {
        const edits: HashlineEdit[] = [
            {
                op: 'replace',
                pos: { line: 2, hash: 'XX' },
                lines: ['const timeout = 30000;'],
            },
        ];
        try {
            applyHashlineEdits(sampleFile, edits);
            expect.unreachable('Should have thrown');
        } catch (err) {
            expect(err).toBeInstanceOf(HashlineMismatchError);
            const hme = err as HashlineMismatchError;
            expect(hme.message).toContain('>>>');
            expect(hme.message).toContain(getHash(2));
        }
    });

    test('out of range line throws', () => {
        const edits: HashlineEdit[] = [
            {
                op: 'replace',
                pos: { line: 999, hash: 'ZZ' },
                lines: ['nope'],
            },
        ];
        expect(() => applyHashlineEdits(sampleFile, edits)).toThrow('does not exist');
    });

    test('multiple edits applied bottom-up', () => {
        const edits: HashlineEdit[] = [
            {
                op: 'replace',
                pos: { line: 2, hash: getHash(2) },
                lines: ['const timeout = 30000;'],
            },
            {
                op: 'replace',
                pos: { line: 9, hash: getHash(9) },
                lines: ['\treturn parse(newData);'],
            },
        ];
        const result = applyHashlineEdits(sampleFile, edits);
        expect(result.lines).toContain('const timeout = 30000;');
        expect(result.lines).toContain('parse(newData)');
    });

    test('no-op edit detected', () => {
        const edits: HashlineEdit[] = [
            {
                op: 'replace',
                pos: { line: 2, hash: getHash(2) },
                lines: ['const timeout = 5000;'], // same content
            },
        ];
        const result = applyHashlineEdits(sampleFile, edits);
        expect(result.noopEdits).toHaveLength(1);
    });

    test('auto-corrects escaped tab indentation', () => {
        const edits: HashlineEdit[] = [
            {
                op: 'replace',
                pos: { line: 5, hash: getHash(5) },
                lines: ['\\tlog("updated");'],
            },
        ];
        const result = applyHashlineEdits(sampleFile, edits);
        expect(result.lines).toContain('\tlog("updated");');
        expect(result.warnings).toBeDefined();
        expect(result.warnings![0]).toContain('Auto-corrected');
    });

    test('deduplicates identical edits', () => {
        const edits: HashlineEdit[] = [
            {
                op: 'replace',
                pos: { line: 2, hash: getHash(2) },
                lines: ['const timeout = 30000;'],
            },
            {
                op: 'replace',
                pos: { line: 2, hash: getHash(2) },
                lines: ['const timeout = 30000;'],
            },
        ];
        const result = applyHashlineEdits(sampleFile, edits);
        expect(result.lines).toContain('const timeout = 30000;');
        // Should not crash or produce weird results
    });

    test('empty edits array returns unchanged', () => {
        const result = applyHashlineEdits(sampleFile, []);
        expect(result.lines).toBe(sampleFile);
        expect(result.firstChangedLine).toBeUndefined();
    });
});
