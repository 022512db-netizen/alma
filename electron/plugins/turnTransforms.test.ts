import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { pluginHooks } from './hooks';
import { setIsolatedThreadLookup } from './isolation';
import { transformSystemPrompt, transformTurnParams, wantsTurnParams } from './turnTransforms';

const turn = { threadId: 't1', model: 'm', providerId: 'p' };

describe('the hooks that rewrite a turn (postmortem 485)', () => {
    const subs: { dispose(): void }[] = [];
    beforeEach(() => {
        vi.spyOn(console, 'log').mockImplementation(() => {});
        vi.spyOn(console, 'error').mockImplementation(() => {});
    });
    afterEach(() => {
        for (const s of subs.splice(0)) s.dispose();
        setIsolatedThreadLookup(() => false);
        vi.restoreAllMocks();
    });

    it('gives each handler the prompt the one before it left', async () => {
        subs.push(pluginHooks.register('a', 'chat.system.transform', (i, o) => void (o!.systemPrompt = `${i.systemPrompt}+a`)));
        subs.push(pluginHooks.register('b', 'chat.system.transform', (i, o) => void (o!.systemPrompt = `${i.systemPrompt}+b`)));
        expect(await transformSystemPrompt(turn, 'base')).toBe('base+a+b');
    });

    it('keeps the prompt when a handler throws or answers no text', async () => {
        subs.push(
            pluginHooks.register('a', 'chat.system.transform', () => {
                throw new Error('boom');
            })
        );
        subs.push(pluginHooks.register('b', 'chat.system.transform', (_i, o) => void (o!.systemPrompt = '  ')));
        expect(await transformSystemPrompt(turn, 'base')).toBe('base');
    });

    it("does not show an isolated thread's prompt to plugins", async () => {
        setIsolatedThreadLookup(id => id === 't1');
        const handler = vi.fn();
        subs.push(pluginHooks.register('a', 'chat.system.transform', handler));
        expect(await transformSystemPrompt(turn, 'base')).toBe('base');
        expect(handler).not.toHaveBeenCalled();
    });

    it('hands a hooks.json command the current values', async () => {
        let json = '';
        subs.push(pluginHooks.register('a', 'chat.params.transform', (i, o) => void (o!.params = { ...i.params, topK: 4 })));
        subs.push(pluginHooks.register('b', 'chat.params.transform', i => void (json = JSON.stringify(i))));
        await transformTurnParams(turn, { maxTokens: 100 });
        expect(JSON.parse(json)).toEqual({ ...turn, params: { maxTokens: 100, topK: 4 } });
    });

    it('takes parameters set as an object or one by one, and only ones a request can carry', async () => {
        expect(wantsTurnParams()).toBe(false);
        subs.push(pluginHooks.register('a', 'chat.params.transform', (_i, o) => void (o!.params = { temperature: 0.5 })));
        subs.push(pluginHooks.register('b', 'chat.params.transform', (_i, o) => void (o!.params!.topP = 0.9)));
        subs.push(pluginHooks.register('c', 'chat.params.transform', (_i, o) => void (o!.params = { topP: 7, topK: 1.5, maxTokens: 0, temperature: Number.NaN })));
        expect(wantsTurnParams()).toBe(true);
        expect(await transformTurnParams(turn, { maxTokens: 100 })).toEqual({ maxTokens: 100, temperature: 0.5, topP: 0.9 });
    });
});
