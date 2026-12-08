import { describe, expect, it } from 'vitest';
import { pluginHooks } from './hooks';

describe('pluginHooks.triggerFor', () => {
    it('runs only the named plugin’s handlers, so a late plugin hears thread.activated without the others hearing it twice', async () => {
        const heard: string[] = [];
        const input = { threadId: 't1', title: 'x', usage: { promptTokens: 10, completionTokens: 5, totalTokens: 15 } };
        const a = pluginHooks.register('late-plugin', 'thread.activated', i => void heard.push(`late:${i.threadId}:${i.usage?.totalTokens}`));
        const b = pluginHooks.register('other-plugin', 'thread.activated', i => void heard.push(`other:${i.threadId}`));
        try {
            await pluginHooks.triggerFor('late-plugin', 'thread.activated', input);
            expect(heard).toEqual(['late:t1:15']);
        } finally {
            a.dispose();
            b.dispose();
        }
    });

    it('triggerExcept leaves one plugin out: app.ready after the Go server ran hooks.json (G52)', async () => {
        const heard: string[] = [];
        const a = pluginHooks.register('__file-hooks__', 'app.ready', i => void heard.push(`file:${i.version}`), { priority: -10 });
        const b = pluginHooks.register('some-plugin', 'app.ready', i => void heard.push(`plugin:${i.version}`));
        try {
            await pluginHooks.triggerExcept('__file-hooks__', 'app.ready', { version: '1.2.3' });
            expect(heard).toEqual(['plugin:1.2.3']);
            heard.length = 0;
            await pluginHooks.trigger('app.ready', { version: '1.2.3' });
            expect(heard).toEqual(['plugin:1.2.3', 'file:1.2.3']);
        } finally {
            a.dispose();
            b.dispose();
        }
    });
});
