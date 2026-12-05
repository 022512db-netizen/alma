import { describe, expect, it } from 'vitest';
import { channelReasoningEffort } from './channel-effort';

describe('channelReasoningEffort', () => {
    const settings = {
        telegram: { reasoningEffort: 'high' },
        discord: { reasoningEffort: '' },
        feishu: { reasoningEffort: 'low' },
        lark: { reasoningEffort: 'bogus' },
    };

    it("takes the channel's own setting", () => {
        expect(channelReasoningEffort('telegram', settings)).toBe('high');
        expect(channelReasoningEffort('telegram-group', settings)).toBe('high');
        expect(channelReasoningEffort('feishu', settings)).toBe('low');
    });

    it("keeps the thread's effort when the channel has none", () => {
        expect(channelReasoningEffort('discord', settings)).toBeUndefined();
        expect(channelReasoningEffort('lark', settings)).toBeUndefined();
        expect(channelReasoningEffort('weixin', settings)).toBeUndefined();
        expect(channelReasoningEffort('desktop', settings)).toBeUndefined();
        expect(channelReasoningEffort(undefined, settings)).toBeUndefined();
        expect(channelReasoningEffort('telegram', null)).toBeUndefined();
    });

    it('reads settings lazily, only for a channel turn', () => {
        let reads = 0;
        const get = () => {
            reads++;
            return settings;
        };
        expect(channelReasoningEffort('desktop', get)).toBeUndefined();
        expect(reads).toBe(0);
        expect(channelReasoningEffort('telegram', get)).toBe('high');
        expect(reads).toBe(1);
        expect(channelReasoningEffort('telegram', () => { throw new Error('bad json'); })).toBeUndefined();
    });
});
