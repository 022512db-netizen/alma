import { describe, expect, it } from 'vitest';
import { splitDiscordMessage } from './discord-chunks';

describe('splitDiscordMessage', () => {
    it('keeps short text as one message', () => {
        expect(splitDiscordMessage('hello')).toEqual(['hello']);
    });

    it('splits 2500 chars instead of truncating, every part within the limit', () => {
        const text = 'a'.repeat(2500);
        const parts = splitDiscordMessage(text);
        expect(parts.length).toBe(2);
        expect(parts.every(p => p.length <= 2000)).toBe(true);
        expect(parts.join('')).toBe(text);
    });

    it('prefers line boundaries and keeps every line', () => {
        const lines = Array.from({ length: 120 }, (_, i) => `line ${i} ${'x'.repeat(30)}`);
        const parts = splitDiscordMessage(lines.join('\n'));
        expect(parts.length).toBeGreaterThan(1);
        expect(parts.every(p => p.length <= 2000)).toBe(true);
        expect(parts.flatMap(p => p.split('\n'))).toEqual(lines);
    });

    it('falls back to spaces, then never breaks a surrogate pair', () => {
        const words = Array.from({ length: 600 }, (_, i) => `w${i}`).join(' ');
        const wordParts = splitDiscordMessage(words);
        expect(wordParts.join(' ')).toBe(words);

        const emoji = '😀'.repeat(1500);
        const emojiParts = splitDiscordMessage(emoji);
        expect(emojiParts.join('')).toBe(emoji);
        expect(emojiParts.every(p => !/[\ud800-\udbff]$/.test(p))).toBe(true);
    });

    it('closes and reopens a code fence that spans a cut', () => {
        const code = Array.from({ length: 150 }, (_, i) => `const v${i} = ${i}; // ${'.'.repeat(10)}`).join('\n');
        const parts = splitDiscordMessage(`Intro\n\`\`\`ts\n${code}\n\`\`\`\nDone`);
        expect(parts.length).toBeGreaterThan(1);
        expect(parts.every(p => p.length <= 2000)).toBe(true);
        expect(parts[0].endsWith('\n```')).toBe(true);
        expect(parts[1].startsWith('```ts\n')).toBe(true);
        for (const part of parts) expect((part.match(/^```/gm) ?? []).length % 2).toBe(0);
        expect(parts.at(-1)!.endsWith('```\nDone')).toBe(true);
    });
});
