import { describe, expect, it, vi } from 'vitest';
import { pluginHooks } from './hooks';
import { statusBarManager } from './statusBarManager';

describe('status bar items carry the thread their hook was about', () => {
    it("tags the text with the hook's thread, also after an await, and none outside a hook (Discord: tangcuyu)", async () => {
        vi.spyOn(console, 'log').mockImplementation(() => {});
        const item = statusBarManager.createItem('tok', { id: 'counter' });
        item.show();
        const sub = pluginHooks.register('tok', 'thread.activated', async i => {
            await new Promise(r => setTimeout(r, 1));
            item.text = `Tokens for ${i.threadId}`;
        });
        const threadOf = () => statusBarManager.getVisibleItems().find(s => s.id === 'tok:counter')?.threadId;
        try {
            await pluginHooks.trigger('thread.activated', { threadId: 'left' } as never);
            expect(threadOf()).toBe('left');
            await pluginHooks.triggerFor('tok', 'thread.activated', { threadId: 'right' } as never);
            expect(threadOf()).toBe('right');
            item.text = 'idle';
            expect(threadOf()).toBeUndefined();
        } finally {
            sub.dispose();
            item.dispose();
        }
    });
});
