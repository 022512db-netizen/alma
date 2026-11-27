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
});
