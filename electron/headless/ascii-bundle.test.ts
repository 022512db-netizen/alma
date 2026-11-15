import { describe, expect, it } from 'vitest';
import { asciiBundle } from './ascii-bundle';

// Each program yields a value; the ASCII rewrite must yield the same one.
const programs = [
    String.raw`/星期|礼拜/.test('礼拜三')`,
    String.raw`'x星期'.replace(/[一-龥]+/g, '-')`,
    String.raw`/[一-龥]/u.test('中')`,
    String.raw`/😀+/u.exec('a😀😀b')[0]`,
    String.raw`/😀/.test('😀')`,
    String.raw`/[😀]/u.test('😀')`,
    String.raw`/(?<年>\d+)年/.exec('2026年').groups['年']`,
    String.raw`/\。/.test('。')`,
    String.raw`/\\中/.test('\\中')`,
    String.raw`/[\]中]/.test('中')`,
    String.raw`/a/.test('a') && /é/i.test('É')`,
    'String.raw`a—${1 + 1}\\n中${"x"}`',
    'String.raw`—`',
    'String.raw`\\u{zz}—`',
    '`中${1}—${2}é`',
    "'中' + \"\\é\"",
    "tag => 1, String.raw`ok` + '中'",
];

describe('asciiBundle', () => {
    for (const src of programs) {
        it(src, () => {
            const out = asciiBundle(`globalThis.__v = (${src});`);
            expect(out).toMatch(/^[\x00-\x7f]*$/);
            const run = (code: string) => new Function(code + '; return globalThis.__v;')();
            expect(run(out)).toEqual(run(`globalThis.__v = (${src});`));
        });
    }

    it('escapes comments', () => {
        const out = asciiBundle('/*! © Jimmy Wärting */\nconst a = 1; // 中\n/* — */');
        expect(out).toBe('/*! \\u00A9 Jimmy W\\u00E4rting */\nconst a = 1; // \\u4E2D\n/* \\u2014 */');
    });

    it('leaves ASCII code alone', () => {
        const code = 'const a = /x/;\n';
        expect(asciiBundle(code)).toBe(code);
    });

    it('refuses what it cannot rewrite', () => {
        expect(() => asciiBundle('const t = tag`中`;')).toThrow(/tag template/);
    });
});
