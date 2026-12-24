import { describe, expect, it } from 'vitest';
import { isBotLaneThread, notBotLaneSql } from './bot-lane';

describe('isBotLaneThread', () => {
    it("is the hidden thread a bot room's member thinks in", () => {
        expect(isBotLaneThread({ metadata: { teamChannel: true, botLane: { botId: 'alma', roomThreadId: 'r1' } } })).toBe(true);
        expect(isBotLaneThread({ metadata: { botLane: { botId: 'alma', roomThreadId: 'r1' } } })).toBe(true);
    });
    it('is nothing else', () => {
        for (const metadata of [undefined, null, {}, { teamChannel: true }, { botLane: null }, { botRoom: true }]) {
            expect(isBotLaneThread({ metadata })).toBe(false);
        }
        expect(isBotLaneThread({})).toBe(false);
    });
});

describe('notBotLaneSql', () => {
    it('names the metadata column of its alias', () => {
        expect(notBotLaneSql('t.')).toContain("json_extract(t.metadata, '$.botLane')");
        expect(notBotLaneSql()).not.toContain('t.metadata');
    });
});
