import { beforeEach, describe, expect, it, vi } from 'vitest';

const db = vi.hoisted(() => ({ active: vi.fn(), mappings: vi.fn(), sqlite: vi.fn() }));
vi.mock('../database-sqlite', () => ({
    databaseService: {
        getActiveChannelMapping: db.active,
        getChannelMappingsForUser: db.mappings,
        getSqlite: db.sqlite,
    },
}));
import { ChannelMappingService } from './channel-mapping';

const mapping = (isActive: boolean | null) => ({
    id: 'mapping',
    platform: 'discord',
    externalChatId: 'chat',
    externalUserId: 'user',
    threadId: 'thread',
    isActive,
    createdAt: '2026-09-13T00:00:00Z',
    updatedAt: '2026-09-13T00:00:00Z',
});

beforeEach(() => vi.resetAllMocks());
describe('channel mapping storage boundary', () => {
    it('does not invent an active state for legacy NULL while preserving source IDs', () => {
        db.mappings.mockReturnValue([mapping(null), mapping(false), mapping(true)]);
        const result = new ChannelMappingService().getUserMappings('discord', 'user');
        expect(result.map(row => row.isActive)).toEqual([false, false, true]);
        expect(result.every(row => row.threadId === 'thread' && row.externalChatId === 'chat')).toBe(true);
    });
    it('normalizes the active lookup and preserves a missing mapping', () => {
        const service = new ChannelMappingService();
        db.active.mockReturnValue(mapping(true));
        expect(service.getActiveMapping('discord', 'chat', 'user')?.isActive).toBe(true);
        db.active.mockReturnValue(undefined);
        expect(service.getActiveMapping('discord', 'chat', 'user')).toBeUndefined();
    });
    it('handles unavailable SQLite without crashing a channel lookup', () => {
        db.sqlite.mockReturnValue(null);
        const service = new ChannelMappingService();
        expect(service.getMappingByThreadId('thread')).toBeUndefined();
        expect(service.getAnyMappingByThreadId('thread')).toBeUndefined();
    });
});
