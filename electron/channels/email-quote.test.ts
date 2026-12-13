import { describe, expect, it } from 'vitest';
import { bareAddress, inboundEmailText, splitQuotedReply } from './email-quote';

describe('splitQuotedReply', () => {
    it('splits a Chinese Gmail reply at 于…写道', () => {
        const body = [
            '你好 yetone，',
            '',
            '想跟进一下，之前候补的 README 顶部赞助位目前是否有空位了？',
            '',
            'DragTokens团队',
            '',
            'yetone <me@example.com> 于2026年10月29日周四 22:41写道：',
            '> 你好，已将 DragTokens 加入候补名单，按顺序安排。',
            '> yetone',
        ].join('\n');
        const r = splitQuotedReply(body);
        expect(r.fresh).toContain('想跟进一下');
        expect(r.fresh).not.toContain('候补名单');
        expect(r.quoted).toMatch(/^yetone <me@example.com> 于2026年/);
        expect(r.quoted).toContain('候补名单');
    });

    it('splits an English Gmail reply whose attribution wraps', () => {
        const body = 'Sounds good, $800 works.\n\nOn Thu, Oct 29, 2026 at 10:41 PM yetone <\nme@example.com> wrote:\n> Our price is $800/month.';
        const r = splitQuotedReply(body);
        expect(r.fresh).toBe('Sounds good, $800 works.');
        expect(r.quoted).toContain('$800/month');
    });

    it('does not swallow the line right above the attribution', () => {
        const r = splitQuotedReply('收到，谢谢\nyetone <me@example.com> 于2026年11月13日周五 11:12写道：\n> 报价 $800');
        expect(r.fresh).toBe('收到，谢谢');
        const w = splitQuotedReply('好的\n\nyetone <\nme@example.com> 于2026年11月13日周五 11:12写道：\n> 报价');
        expect(w.fresh).toBe('好的');
    });

    it('splits Outlook and plain > quotes', () => {
        expect(splitQuotedReply('ok\n\n-----Original Message-----\nFrom: me').fresh).toBe('ok');
        expect(splitQuotedReply('Thanks!\n\nFrom: A <a@x.com>\nSent: Monday\nTo: B').fresh).toBe('Thanks!');
        expect(splitQuotedReply('yes\n> line one\n> line two').fresh).toBe('yes');
    });

    it('keeps a message with no history whole', () => {
        expect(splitQuotedReply('Hello there\n\nOn the other hand, we wrote nothing.')).toEqual({
            fresh: 'Hello there\n\nOn the other hand, we wrote nothing.',
            quoted: '',
        });
        // A bare forward has nothing above the history: it is all the message.
        expect(splitQuotedReply('-----Original Message-----\nbody').quoted).toBe('');
    });
});

describe('inboundEmailText', () => {
    it("labels the history and names the user's address", () => {
        const t = inboundEmailText('Follow-up?\n\nyetone <me@example.com> 于2026年10月29日周四 22:41写道：\n> $2000/month', 'me@example.com');
        expect(t.startsWith('Follow-up?\n\n[Earlier messages quoted below')).toBe(true);
        expect(t).toContain("Anything written by me@example.com there is the user's own words");
        expect(t.endsWith('> $2000/month')).toBe(true);
    });

    it('leaves a plain message unchanged', () => {
        expect(inboundEmailText('  hi  ', 'a@b.c')).toBe('hi');
    });
});

describe('bareAddress', () => {
    it('takes the address out of a display form', () => {
        expect(bareAddress('Sam <Partner@example.com>')).toBe('partner@example.com');
        expect(bareAddress('a@b.c')).toBe('a@b.c');
        expect(bareAddress(null)).toBe('');
    });
});

describe('triage prompt', () => {
    it("names the user's own address next to the sender", async () => {
        const { buildTriagePrompt } = await import('../personal/policy');
        const { prompt } = buildTriagePrompt(
            { source: 'email', from: 'Sam <partner@example.com>', self: 'me@example.com', subject: '赞助合作', text: '跟进一下' },
            [],
            true
        );
        expect(prompt).toContain('From: Sam <partner@example.com>');
        expect(prompt).toContain("To: the user (me@example.com). Anything me@example.com wrote, quoted below, is the user's own words");
        expect(buildTriagePrompt({ source: 'telegram', text: 'hi' }, [], true).prompt).not.toContain('To: the user');
    });

    it("triage reads the user's USER.md (Discord: Aice)", async () => {
        const { buildTriagePrompt } = await import('../personal/policy');
        const { system, prompt } = buildTriagePrompt(
            { source: 'email', from: 'bank@example.com', text: 'Your statement is ready' },
            [],
            true,
            '  Statements from my bank matter.\n'
        );
        expect(prompt).toContain('About the user (USER.md):\nStatements from my bank matter.');
        expect(system).toContain('outranks these defaults');
        const bare = buildTriagePrompt({ source: 'email', text: 'hi' }, [], true, ' ');
        expect(bare.prompt + bare.system).not.toContain('USER.md');
    });

    it('triage reads what memory holds about the message (Discord: Aice)', async () => {
        const { buildTriagePrompt, triageMemoryQuery } = await import('../personal/policy');
        const m = { source: 'email' as const, from: 'Lee <lee@school.example>', subject: 'Field trip', text: 'Sign the form by Friday' };
        expect(triageMemoryQuery(m)).toBe('Lee <lee@school.example>\nField trip\nSign the form by Friday');
        const { system, prompt } = buildTriagePrompt(m, [], true, '', ['  My daughter goes to the school Lee teaches at. ', ' ']);
        expect(prompt).toContain('What Alma remembers about the user:\n- My daughter goes to the school Lee teaches at.');
        expect(system).toContain('What Alma remembers about the user');
        const none = buildTriagePrompt(m, [], true, '', [' ']);
        expect(none.prompt + none.system).not.toContain('remembers');
    });
});
