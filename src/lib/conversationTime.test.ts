import { describe, expect, it } from 'vitest';
import { conversationChronology, messageSendTime, messageOriginMetadata } from './conversationTime';
describe('user participation chronology', () => {
    it('preserves the remote sender zone and cron identity, but does not invent unknown zones', () => {
        expect(messageOriginMetadata({ sentAtTimeZone: 'America/New_York', cronRunId: 'run' }, 'cron')).toEqual({
            sentAtTimeZone: 'America/New_York',
            cronRunId: 'run',
            source: 'cron',
        });
        expect(messageOriginMetadata({ sentAtTimeZone: 'not-a-zone' }).sentAtTimeZone).toBe('unknown');
        expect(messageOriginMetadata().sentAtTimeZone).toBe('unknown');
    });
    it('separates user conversation boundaries from background task activity', () => {
        const user = (createdAt: string, text = 'work record', metadata = {}) => ({
            createdAt,
            metadata,
            message: { role: 'user', parts: [{ type: 'text', text }] },
        });
        const rows = [
            user('2026-09-01T10:00:00Z'),
            user('2026-09-10T10:00:00Z'),
            user('2026-09-13T10:00:00Z', 'automatic task', { source: 'cron' }),
            user('2026-09-13T11:00:00Z', '[System Event - CronJob "remind"]'),
            user('2026-09-13T12:00:00Z', 'summary', { isCompactionIndicator: true }),
            { ...user('2026-09-13T13:00:00Z'), parentToolCallId: 'task' },
        ];
        expect(conversationChronology(rows)).toEqual({
            firstUserMessageAt: '2026-09-01T10:00:00.000Z',
            lastUserMessageAt: '2026-09-10T10:00:00.000Z',
            coverage: 'active-path',
        });
    });
    it('reports unknown timestamps honestly and uses a valid fallback', () => {
        expect(messageSendTime({ createdAt: 'invalid', timestamp: '2026-09-01T10:00:00Z' })?.toISOString()).toBe('2026-09-01T10:00:00.000Z');
        expect(conversationChronology([{ message: { role: 'user' } }]).firstUserMessageAt).toBeNull();
    });
});
