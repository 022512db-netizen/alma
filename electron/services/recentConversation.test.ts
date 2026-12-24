import { describe, expect, it } from 'vitest';
import { recentConversation } from './cronService';

const row = (role: string, text: string) => ({ message: { role, parts: [{ type: 'text', text }] } });

// The Go twin is cronops.RecentConversation (recent_test.go).
describe('recentConversation', () => {
    it('keeps the start and the end of a long message', () => {
        const long = '😀'.repeat(201);
        expect(recentConversation([row('user', long), row('assistant', long)])).toBe(
            `user: ${'😀'.repeat(50)} … ${'😀'.repeat(150)}\nassistant: ${long}`
        );
    });

    it('keeps the question at the end of the newest reply', () => {
        const got = recentConversation([row('assistant', `x${'😀'.repeat(900)}要哪个？`)]);
        expect(got.startsWith('assistant: x😀')).toBe(true);
        expect(got.endsWith('😀要哪个？')).toBe(true);
        expect(got).toBe(Buffer.from(got, 'utf8').toString('utf8'));
    });

    it('keeps the last eight', () => {
        const got = recentConversation(Array.from({ length: 30 }, (_, i) => row('user', `m${i}`)));
        expect(got.split('\n')).toEqual(Array.from({ length: 8 }, (_, i) => `user: m${22 + i}`));
    });
});
