import { describe, expect, it } from 'vitest';
import { isUserRequest, latestUserText, pickReplyTarget, repeatedReply, routineReplyTo, type PathRow } from './replyTarget';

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

    it('the interrupted turn answers the message that started it, not one sent mid-turn and handled on its own', () => {
        // Hand test on 0.4.467: A started a turn, B arrived mid-turn and went to
        // run r1 (side reply s), then A's answer landed quoting B.
        const a = user('uA', '查一下磁盘和内存');
        const b = user('uB', '另外：Downloads 里最大的 3 个文件', { steering: true, personalBusy: true, personalDispatch: 'r1' });
        const path = [a, b, bot('s', '好，我另开一个任务'), bot('aA', '磁盘剩 71G')];
        expect(pickReplyTarget(path, 'main', { before: 'aA' })?.messageId).toBe('uA');
        // Still waiting for its run to be known: handled on its own all the same.
        const pending = [a, user('uB', 'x', { steering: true, personalBusy: true }), bot('aA')];
        expect(pickReplyTarget(pending, 'main', { before: 'aA' })?.messageId).toBe('uA');
        // A steer the turn took in (no run could start) is what that turn answers last.
        const taken = [a, user('uB', 'x', { steering: true, personalBusy: false }), bot('aA')];
        expect(pickReplyTarget(taken, 'main', { before: 'aA' })).toBeNull();
        // The run's own result still quotes B by id.
        expect(pickReplyTarget(path, 'main', { to: 'uB', always: true })?.messageId).toBe('uB');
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

describe('repeatedReply', () => {
    const at = (row: PathRow, iso: string): PathRow => ({ ...row, createdAt: iso });
    const ANSWER = '现在那个 chat（w2:p21）还在写代码。等它提交，我直接合进 main 并发版，不再问你。';
    const AGAIN = '那个 chat（w2:p21）还在写代码，等它提交我就直接合进 main 并发版，不再来问你。';
    const NUDGE = user('n', '[System: Your last message told the user you would do something. Do it now…]', { personalNudge: true });

    it('the nudged turn restating the answer it just gave repeats it', () => {
        const path = [user('u', '为什么还不上线？'), at(bot('a1', ANSWER), '2026-11-04T17:09:24Z'), NUDGE, at(bot('a2', AGAIN), '2026-11-04T17:09:48Z')];
        expect(repeatedReply(path, 'a2')).toBe('a1');
        // The first answer repeats nothing.
        expect(repeatedReply(path, 'a1')).toBeNull();
    });

    it('the nudged turn answering "(no output)" repeats it too: nothing new to say', () => {
        const path = [user('u', '进度如何了？'), bot('a1', '已经合进 main 了，CI 过了我就发版。'), NUDGE, bot('a2', '(no output)')];
        expect(repeatedReply(path, 'a2')).toBe('a1');
        // Without a nudge in between, "(no output)" is not this rule's business.
        expect(repeatedReply([user('u', 'hi'), bot('a1', '已经合进 main 了，CI 过了我就发版。'), bot('a2', '(no output)')], 'a2')).toBeNull();
    });

    it('two near-identical replies back to back, nothing in between', () => {
        expect(repeatedReply([user('u', 'q'), bot('a1', ANSWER), bot('a2', AGAIN)], 'a2')).toBe('a1');
    });

    it('the user asking again in between makes it a new answer', () => {
        expect(repeatedReply([user('u', 'q'), bot('a1', ANSWER), user('u2', '再说一遍？'), bot('a2', AGAIN)], 'a2')).toBeNull();
    });

    it('a reply that says something new is not a repeat', () => {
        const path = [user('u', 'q'), bot('a1', ANSWER), NUDGE, bot('a2', '改好了，也发出去了：session chip 现在有 paneId 就跳 herdr chat，0.4.446 在打包。')];
        expect(repeatedReply(path, 'a2')).toBeNull();
    });

    it('skips rows nobody sees and tool-only rows when looking back', () => {
        const toolsOnly: PathRow = { id: 't', message: { role: 'assistant', parts: [{ type: 'tool-Bash', state: 'output-available' }] } };
        const hidden = bot('h', 'something else entirely, hidden already', { personalDuplicateOf: 'x' });
        expect(repeatedReply([user('u', 'q'), bot('a1', ANSWER), hidden, toolsOnly, NUDGE, bot('a2', AGAIN)], 'a2')).toBe('a1');
    });

    it('far apart in time is a new answer', () => {
        const path = [user('u', 'q'), at(bot('a1', ANSWER), '2026-11-04T10:00:00Z'), at(bot('a2', AGAIN), '2026-11-04T12:00:00Z')];
        expect(repeatedReply(path, 'a2')).toBeNull();
    });

    it('unknown or user ids repeat nothing', () => {
        expect(repeatedReply([user('u', 'q')], 'missing')).toBeNull();
        expect(repeatedReply([bot('a1', ANSWER), user('u', ANSWER)], 'u')).toBeNull();
    });
});
