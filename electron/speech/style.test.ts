import { beforeEach, describe, expect, it } from 'vitest';
import { cleanStyle, deriveSpeechStyle, resetSpeechStyleCache, SPEECH_STYLE_SYSTEM } from './style';

describe('speech style', () => {
    beforeEach(() => resetSpeechStyleCache());

    it('asks the small model once per text, sharing the call in flight', async () => {
        const asked: Array<[string, string]> = [];
        const small = async (system: string, prompt: string) => {
            asked.push([system, prompt]);
            return '"Warm and calm, unhurried."\nextra line';
        };
        const [a, b] = await Promise.all([deriveSpeechStyle('  A long goodnight story.  ', small), deriveSpeechStyle('A long goodnight story.', small)]);
        expect(a).toBe('Warm and calm, unhurried.');
        expect(b).toBe(a);
        expect(await deriveSpeechStyle('A long goodnight story.', small)).toBe(a);
        expect(asked).toEqual([[SPEECH_STYLE_SYSTEM, 'A long goodnight story.']]);
    });

    it('answers null without a model, on a failure or past the timeout, and asks again next time', async () => {
        expect(await deriveSpeechStyle('text', null)).toBeNull();
        let calls = 0;
        const failing = async () => {
            calls++;
            throw new Error('down');
        };
        expect(await deriveSpeechStyle('text', failing)).toBeNull();
        expect(await deriveSpeechStyle('text', failing)).toBeNull();
        expect(calls).toBe(2);
        const slow = () => new Promise<string>(r => setTimeout(() => r('late'), 200));
        expect(await deriveSpeechStyle('other', slow, 10)).toBeNull();
    });

    it('keeps one line without quotes, at most 200 characters', () => {
        expect(cleanStyle('  「温柔，慢一点」  ')).toBe('温柔，慢一点');
        expect(cleanStyle('')).toBeNull();
        expect(cleanStyle(null)).toBeNull();
        expect(Array.from(cleanStyle('字'.repeat(300))!).length).toBe(200);
    });
});
