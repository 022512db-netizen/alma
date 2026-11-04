import { describe, expect, it } from 'vitest';
import { isUserRequest, latestUserText, pickReplyTarget, routineReplyTo, type PathRow } from './replyTarget';

const user = (id: string, text: string, metadata: Record<string, unknown> = {}): PathRow => ({
    id,
    message: { role: 'user', parts: [{ type: 'text', text }] },
    metadata,
});
const bot = (id: string, text = 'ok', metadata: Record<string, unknown> = {}): PathRow => ({
    id,
    message: { role: 'assistant', parts: [{ type: 'text', text }] },
    metadata,
});

describe('isUserRequest', () => {
    it('is the user’s own words, not turns written in their place', () => {
        expect(isUserRequest(user('u', '查一下天气'))).toBe(true);
        expect(isUserRequest(user('u', '[System: Your last message told the user…]', { personalNudge: true }))).toBe(false);
        expect(isUserRequest(user('u', '[System: anything]'))).toBe(false);
        expect(isUserRequest(user('u', '[The user approved request ab12] You may now…', { personalApprovalId: 'ab12' }))).toBe(false);
        expect(isUserRequest(user('u', '[System Event - CronJob x] do it'))).toBe(false);
        expect(isUserRequest(bot('a'))).toBe(false);
        expect(isUserRequest(undefined)).toBe(false);
        // An image with no text is still something the user sent.
        expect(isUserRequest({ id: 'f', message: { role: 'user', parts: [{ type: 'file', url: 'x' }] } })).toBe(true);
    });
});

describe('pickReplyTarget', () => {
    it('quotes nothing for a reply right under the message it answers', () => {
        const path = [user('u1', 'hi'), bot('a1')];
        expect(pickReplyTarget(path, 'main', { before: 'a1' })).toBeNull();
        expect(pickReplyTarget([user('u1', 'hi')], 'main', { to: 'u1' })).toBeNull();
    });

    it('quotes the request once something landed in between', () => {
        // u1 asked; u2 was sent mid-turn and answered on the side; then a1 lands.
        const path = [user('u1', 'Find flights to Tokyo'), user('u2', 'also hotels'), bot('s2', 'sure'), bot('a1')];
        expect(pickReplyTarget(path, 'main', { to: 'u1' })).toEqual({ messageId: 'u1', threadId: 'main', role: 'user', excerpt: 'Find flights to Tokyo' });
        // The side reply sits under u2 already: no quote; once more rows land, it would.
        expect(pickReplyTarget(path.slice(0, 2), 'main', { to: 'u2' })).toBeNull();
    });

    it('skips the system turn that resumed the work (keep-your-promise nudge)', () => {
        const path = [user('u1', '帮我订周五的餐厅'), bot('a0', '好，我去查一下'), user('n', '[System: do it now]', { personalNudge: true }), bot('a1')];
        expect(pickReplyTarget(path, 'main', { before: 'a1' })?.messageId).toBe('u1');
    });

    it('always quotes a result the user waited for', () => {
        const path = [user('u1', 'Research standing desks'), bot('a1', 'On it')];
        expect(pickReplyTarget(path, 'main', { before: 'a1', always: true })?.messageId).toBe('u1');
        // The in-flight message is not on the path yet: the latest request is the one.
        expect(pickReplyTarget(path, 'main', { before: 'not-yet-saved', always: true })?.messageId).toBe('u1');
        expect(pickReplyTarget([user('u1', 'x')], 'main', { always: true })?.messageId).toBe('u1');
    });

    it('returns null when the request is gone or there is none', () => {
        expect(pickReplyTarget([bot('a1')], 'main', { always: true })).toBeNull();
        expect(pickReplyTarget([user('u1', 'x'), bot('a1')], 'main', { to: 'deleted', always: true })).toBeNull();
        expect(pickReplyTarget([], 'main', { to: 'u1', always: true })).toBeNull();
        // `to` must be a request, and before the answering message.
        expect(pickReplyTarget([bot('a0'), bot('a1')], 'main', { to: 'a0', always: true })).toBeNull();
        expect(pickReplyTarget([bot('a1'), user('u1', 'x')], 'main', { to: 'u1', before: 'a1', always: true })).toBeNull();
    });

    it('snapshots a one-line excerpt with the shared reply rules', () => {
        const long = `# Plan\n\n${'word '.repeat(200)}`;
        const r = pickReplyTarget([user('u1', long)], 'main', { always: true })!;
        expect(r.excerpt.length).toBeLessThanOrEqual(280);
        expect(r.excerpt.startsWith('Plan word')).toBe(true);
        expect(r.excerpt.endsWith('…')).toBe(true);
        // An optimistic bubble can't be pointed at (its id is about to change).
        expect(pickReplyTarget([user('optimistic-1', 'x')], 'main', { always: true })).toBeNull();
    });
});

describe('routineReplyTo', () => {
    const replyTo = { messageId: 'u1', threadId: 'main', role: 'user' as const, excerpt: 'every morning send me the news' };
    it('quotes the ask in the conversation it was made in', () => {
        expect(routineReplyTo({ replyTo }, 'main')).toBe(replyTo);
    });
    it('quotes nothing for a check-in, another conversation, or a routine nobody asked for in chat', () => {
        expect(routineReplyTo({ replyTo, personalCheckIn: true }, 'main')).toBeUndefined();
        expect(routineReplyTo({ replyTo }, 'other')).toBeUndefined();
        expect(routineReplyTo({}, 'main')).toBeUndefined();
        expect(routineReplyTo(undefined, 'main')).toBeUndefined();
        expect(routineReplyTo({ replyTo }, null)).toBeUndefined();
    });
});

describe('latestUserText', () => {
    it('reads the user’s words from stored rows (message.role / message.parts)', () => {
        expect(latestUserText([user('u1', 'hello'), bot('a1', 'hi'), user('u2', '帮我看看机票'), bot('a2')])).toBe('帮我看看机票');
    });
    it('skips system-written turns and text-less messages', () => {
        const image: PathRow = { id: 'f', message: { role: 'user', parts: [{ type: 'file', url: 'x' }] } };
        const path = [
            user('u1', '订周五的餐厅'),
            user('n', '[System: do it now]', { personalNudge: true }),
            user('ap', '[The user approved request ab12] continue', { personalApprovalId: 'ab12' }),
            image,
            bot('a1'),
        ];
        expect(latestUserText(path)).toBe('订周五的餐厅');
    });
    it('is null when the user has said nothing', () => {
        expect(latestUserText([])).toBeNull();
        expect(latestUserText([bot('a1', 'Hi, I am Alma')])).toBeNull();
    });
});
