import { afterEach, describe, expect, it, vi } from 'vitest';
import { pluginHooks } from './hooks';
import { setIsolatedThreadLookup } from './isolation';

describe('isolated threads and plugin hooks', () => {
    afterEach(() => setIsolatedThreadLookup(() => false));

    it("withholds an isolated thread's conversation from plugins, and keeps the guards (Discord: Been)", async () => {
        vi.spyOn(console, 'log').mockImplementation(() => {});
        setIsolatedThreadLookup(id => id === 'blind');
        const heard: string[] = [];
        const subs = [
            pluginHooks.register('mem', 'chat.message.willSend', (i, o) => {
                heard.push(`willSend:${i.threadId}`);
                if (o) o.content = 'recalled memory';
            }),
            pluginHooks.register('mem', 'chat.message.didReceive', i => void heard.push(`didReceive:${i.threadId}`)),
            pluginHooks.register('mem', 'thread.activated', i => void heard.push(`activated:${i.threadId}`)),
            pluginHooks.register('mem', 'tool.didExecute', i => void heard.push(`didExecute:${i.context.threadId}`)),
            pluginHooks.register('guard', 'tool.willExecute', i => void heard.push(`willExecute:${i.context.threadId}`)),
        ];
        try {
            for (const threadId of ['blind', 'open']) {
                const out: { content?: string } = {};
                await pluginHooks.trigger('chat.message.willSend', { threadId, content: 'hi', parts: [], model: 'm', providerId: 'p' }, out);
                expect(out.content).toBe(threadId === 'blind' ? undefined : 'recalled memory');
                await pluginHooks.trigger('chat.message.didReceive', { threadId, message: { id: 'a', role: 'assistant', parts: [] }, model: 'm', providerId: 'p' } as never);
                await pluginHooks.triggerFor('mem', 'thread.activated', { threadId });
                const context = { threadId, messageId: 'x' };
                await pluginHooks.trigger('tool.didExecute', { tool: 'Bash', args: {}, result: 'ok', duration: 1, context }, { result: 'ok' });
                await pluginHooks.trigger('tool.willExecute', { tool: 'Bash', args: {}, context }, {});
            }
            expect(heard).toEqual([
                'willExecute:blind',
                'willSend:open',
                'didReceive:open',
                'activated:open',
                'didExecute:open',
                'willExecute:open',
            ]);
        } finally {
            for (const s of subs) s.dispose();
        }
    });
});
