import { describe, expect, it, vi } from 'vitest';
import { HerdrReplies, cleanReply, parseReplies, repliesOn, repliesPrompt } from './replies';

describe('herdr replies', () => {
    it('parses the model answer', () => {
        expect(parseReplies('{"replies": ["Run the tests", "Push it"]}')).toEqual(['Run the tests', 'Push it']);
        expect(parseReplies('```json\n{"replies": ["好，提交吧"]}\n```')).toEqual(['好，提交吧']);
        expect(parseReplies('Sure: {"replies": ["- **Push** it.", "\\"Open a PR\\"", "push it", "[README](x) 更新一下。"]}')).toEqual([
            'Push it',
            'Open a PR',
            'README 更新一下',
        ]);
        expect(parseReplies('{"replies": ["a", "1", "", 3, "Fix it", "Ship it", "Tag it", "Drop it"]}')).toEqual(['Fix it', 'Ship it', 'Tag it']);
        expect(parseReplies('{"replies": []}')).toEqual([]);
        expect(parseReplies('not json')).toEqual([]);
        expect(parseReplies('{"suggestions": ["x y"]}')).toEqual([]);
        expect(cleanReply('  1. 「好的，推上去」 ')).toBe('好的，推上去');
    });

    it('builds the prompt from the ask and the end of the reply', () => {
        const p = repliesPrompt('  修一下登录  ', '改好了。要不要我顺便把 Android 也改掉？');
        expect(p).toContain('The user\'s last message:\n"""\n修一下登录\n"""');
        expect(repliesPrompt('', 'done')).not.toContain("user's last message");
        const long = repliesPrompt('', '字'.repeat(4050) + 'END');
        expect(long).toContain('…');
        expect(long).toContain('END');
    });

    it('writes a turn once and shares it', async () => {
        let release!: () => void;
        const gate = new Promise<void>(r => (release = r));
        const write = vi.fn(async () => {
            await gate;
            return '{"replies": ["Push it"]}';
        });
        const x = new HerdrReplies(write);
        const all = Promise.all([x.repliesFor('ask', 'Want me to push it?'), x.repliesFor('ask', 'Want me to push it?')]);
        release();
        for (const r of await all) expect(r).toEqual({ replies: ['Push it'], made: true });
        expect(await x.repliesFor('ask', 'Want me to push it?')).toEqual({ replies: ['Push it'], made: true });
        expect(write).toHaveBeenCalledTimes(1);
    });

    it('says why there are none', async () => {
        expect((await new HerdrReplies(null).repliesFor('', 'Want me to push it?')).reason).toBe('no_model');
        expect((await new HerdrReplies(async () => '', () => false).repliesFor('', 'Want me to push it?')).reason).toBe('off');
        const noModel = vi.fn(async () => null);
        const nm = new HerdrReplies(noModel);
        await nm.repliesFor('', 'Want me to push it?');
        expect((await nm.repliesFor('', 'Want me to push it?')).reason).toBe('no_model');
        expect(noModel).toHaveBeenCalledTimes(2);
        const failed = new HerdrReplies(async () => {
            throw new Error('boom');
        });
        expect(await failed.repliesFor('', 'Want me to push it?')).toEqual({ replies: [], made: false, reason: 'failed' });
        expect((await failed.repliesFor('', ' ')).reason).toBe('short');
        expect(await new HerdrReplies(async () => '{"replies": []}').repliesFor('', 'The answer is 42.')).toEqual({ replies: [], made: true });
    });

    it('follows Settings → Chat → Auto suggestions', () => {
        expect(repliesOn(null)).toBe(true);
        expect(repliesOn({ chat: { autoSuggestions: {} } })).toBe(true);
        expect(repliesOn({ chat: { autoSuggestions: { enabled: false } } })).toBe(false);
    });
});
