import Database from 'better-sqlite3';
import { describe, expect, it } from 'vitest';
import { cacheKey, createLiveTranslator, parseTranslations } from './live-translate';

function rig(answer: (blocks: string[]) => (string | null)[] | 'throw') {
    const sqlite = new Database(':memory:');
    const calls: string[][] = [];
    const lines: string[] = [];
    const t = createLiveTranslator({
        sqlite: () => sqlite,
        settings: () => ({ mode: 'bilingual', target: 'zh-Hans', model: 'p:cheap' }),
        generate: async (_model, _system, prompt) => {
            const blocks = JSON.parse(prompt) as string[];
            calls.push(blocks);
            const a = answer(blocks);
            if (a === 'throw') throw new Error('provider down');
            return { text: JSON.stringify(a), model: 'p:cheap' };
        },
        log: line => lines.push(line),
    });
    return { t, calls, lines, sqlite };
}

describe('live translation', () => {
    it('asks the model once per block and answers the second time from the cache', async () => {
        const r = rig(blocks => blocks.map(b => `译:${b}`));
        const first = await r.t.translate(['Hello there.', '## Plan', 'Hello there.']);
        expect(first.translations).toEqual(['译:Hello there.', '译:## Plan', '译:Hello there.']);
        expect(first.hits).toBe(0);
        expect(r.calls).toEqual([['Hello there.', '## Plan']]);

        const again = await r.t.translate(['## Plan', 'Hello there.']);
        expect(again.translations).toEqual(['译:## Plan', '译:Hello there.']);
        expect(again.hits).toBe(2);
        expect(r.calls).toHaveLength(1);
        expect(r.lines.at(-1)).toMatch(/2 block\(s\) → zh-Hans: 2 cache hit\(s\), 0 translated/);
    });

    it('shares a call already running for the same block', async () => {
        let release!: () => void;
        const gate = new Promise<void>(res => (release = res));
        const sqlite = new Database(':memory:');
        let calls = 0;
        const t = createLiveTranslator({
            sqlite: () => sqlite,
            settings: () => ({}),
            generate: async (_m, _s, prompt) => {
                calls++;
                await gate;
                return { text: JSON.stringify((JSON.parse(prompt) as string[]).map(b => `T ${b}`)), model: null };
            },
            log: () => {},
        });
        const a = t.translate(['One block.']);
        const b = t.translate(['One block.']);
        release();
        expect((await a).translations).toEqual(['T One block.']);
        expect((await b).translations).toEqual(['T One block.']);
        expect(calls).toBe(1);
    });

    it('answers null when the model fails, and caches nothing', async () => {
        let fail = true;
        const r = rig(blocks => (fail ? 'throw' : blocks.map(b => `ok ${b}`)));
        expect((await r.t.translate(['Some prose.'])).translations).toEqual([null]);
        fail = false;
        expect((await r.t.translate(['Some prose.'])).translations).toEqual(['ok Some prose.']);
        expect(r.calls).toHaveLength(2);
    });

    it('drops an answer whose length does not match', async () => {
        const r = rig(() => ['only one']);
        expect((await r.t.translate(['First.', 'Second.'])).translations).toEqual([null, null]);
        const n = r.sqlite.prepare('SELECT COUNT(*) AS n FROM live_translations').get() as { n: number };
        expect(n.n).toBe(0);
    });

    it('keys the cache by target and trimmed text', () => {
        expect(cacheKey('zh-Hans', ' Hi. ')).toBe(cacheKey('zh-Hans', 'Hi.'));
        expect(cacheKey('ja', 'Hi.')).not.toBe(cacheKey('zh-Hans', 'Hi.'));
    });

    it('parses fenced and chatty JSON answers strictly', () => {
        expect(parseTranslations('```json\n["a","b"]\n```', 2)).toEqual(['a', 'b']);
        expect(parseTranslations('Here you go: ["a","b"]', 2)).toEqual(['a', 'b']);
        expect(parseTranslations('["a"]', 2)).toBeNull();
        expect(parseTranslations('["a", ""]', 2)).toEqual(['a', null]);
    });
});
