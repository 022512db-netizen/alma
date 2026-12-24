import { describe, expect, it } from 'vitest';
import { chatContextWindow, providerForChat, withChatContextWindow } from './chat-context-window';

const row = () => ({
    id: 'p',
    availableModels: [
        { id: 'a', capabilityOverrides: { contextWindow: 400_000, vision: true } },
        { id: 'b', name: 'B' },
    ],
});

describe('chatContextWindow', () => {
    it('reads the chat’s window for exactly that model', () => {
        const meta = { contextWindows: { 'p:a': 200_000, 'p:b': 0 } };
        expect(chatContextWindow(meta, 'p', 'a')).toBe(200_000);
        expect(chatContextWindow(meta, 'p', 'b')).toBe(0);
        expect(chatContextWindow(meta, 'q', 'a')).toBeUndefined();
    });

    it('ignores anything that is not a whole count of tokens', () => {
        for (const v of ['200000', -1, 1.5, NaN, null, 1e12]) {
            expect(chatContextWindow({ contextWindows: { 'p:a': v } }, 'p', 'a')).toBeUndefined();
        }
        for (const meta of [undefined, null, {}, { contextWindows: [] }, { contextWindows: 'x' }]) {
            expect(chatContextWindow(meta, 'p', 'a')).toBeUndefined();
        }
    });
});

describe('withChatContextWindow', () => {
    it('replaces only that model’s window and leaves the row alone', () => {
        const p = row();
        const got = withChatContextWindow(p, 'a', 200_000);
        expect(got.availableModels[0].capabilityOverrides).toEqual({ contextWindow: 200_000, vision: true });
        expect(got.availableModels[1]).toBe(p.availableModels[1]);
        expect(p).toEqual(row());
    });

    it('0 drops the model’s own window', () => {
        expect(withChatContextWindow(row(), 'a', 0).availableModels[0].capabilityOverrides).toEqual({ vision: true });
    });

    it('a model the row does not list gets an entry', () => {
        expect(withChatContextWindow(row(), 'z', 300_000).availableModels[2]).toEqual({ id: 'z', capabilityOverrides: { contextWindow: 300_000 } });
    });

    it('no window for the chat gives the row itself', () => {
        const p = row();
        expect(providerForChat(p, { contextWindows: { 'p:b': 1000 } }, 'p', 'a')).toBe(p);
    });
});
