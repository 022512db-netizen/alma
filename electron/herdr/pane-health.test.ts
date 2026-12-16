import { describe, expect, it } from 'vitest';
import { activityState } from './live-activity';
import { chatSessionLeft } from './index';
import {
    codexScreenShowsNewSession,
    isBareShellScreen,
    isBillingQuotaWithoutReset,
    parseResetTime,
    parseScreenDisconnected,
    parseScreenUsageLimit,
    transcriptUsageLimit,
    usageLimitIncidentKey,
} from './pane-health';
import { isFree, listWorkspaces } from './task';

describe('pane-health (Discord: Taichi94)', () => {
    it('detects Codex usage limit banner and parses reset time across wrapped lines', () => {
        const now = new Date(2026, 11, 15, 13, 0, 0).getTime();
        const screen = [
            '› refactor model picker',
            '',
            "■ You've hit your usage limit. Upgrade to Plus to continue using Codex",
            '(https://chatgpt.com/explore/plus), or try again at 3:06 PM.',
            '',
            '› ',
        ].join('\n');
        const ul = parseScreenUsageLimit(screen, now);
        expect(ul).not.toBeNull();
        expect(ul?.reset_text).toBe('3:06 PM');
        expect(ul?.reset_at).toBe(new Date(2026, 11, 15, 15, 6, 0).getTime());
    });

    it('does not trigger usage limit on ordinary prose discussing usage limits', () => {
        const screen = ['› explain how usage limit works', 'We detect usage limit errors and schedule automatic recovery.', '› '].join('\n');
        expect(parseScreenUsageLimit(screen)).toBeNull();
    });

    it('detects Codex disconnected screen above Windows PowerShell prompt', () => {
        const screen = [
            'Disconnected from this task. Any running work continues.',
            'To reconnect, run: codex resume 019a5e2c-1111-7222-8333-944455556666',
            'PS C:\\Users\\tester\\repo> ',
        ].join('\n');
        const disc = parseScreenDisconnected(screen);
        expect(disc).toEqual({
            agent: 'codex',
            session_id: '019a5e2c-1111-7222-8333-944455556666',
            command: 'codex resume 019a5e2c-1111-7222-8333-944455556666',
            reason: 'Disconnected from this task. Any running work continues.',
        });
    });

    it('detects Claude synthetic usage limit in transcript and clears after next user message', () => {
        const lines = [
            JSON.stringify({ type: 'user', message: { role: 'user', content: 'hi' } }),
            JSON.stringify({
                type: 'assistant',
                isApiErrorMessage: true,
                apiError: 'usage_limit_reached',
                error: 'rate_limit',
                apiErrorStatus: 429,
                quotaLimits: { status: 'rejected', resetsAt: 1797282000 },
                message: {
                    model: '<synthetic>',
                    role: 'assistant',
                    content: [{ type: 'text', text: "You've hit your weekly limit · resets 5am (Asia/Shanghai)" }],
                },
            }),
        ];
        const ul = transcriptUsageLimit('claude', lines);
        expect(ul?.reset_at).toBe(1797282000 * 1000);
        expect(transcriptUsageLimit('claude', [...lines, JSON.stringify({ type: 'user', message: { role: 'user', content: 'next' } })])).toBeNull();
    });

    it('surfaces usage_limited and disconnected in listWorkspaces and excludes them from isFree', () => {
        const ws = listWorkspaces({
            workspaces: [{ workspace_id: 'w1', label: 'app', worktree: { repo_root: '/repo' } }],
            tabs: [
                { tab_id: 't1', workspace_id: 'w1', label: 'A' },
                { tab_id: 't2', workspace_id: 'w1', label: 'B' },
            ],
            panes: [
                {
                    pane_id: 'hc:p1',
                    workspace_id: 'w1',
                    tab_id: 't1',
                    agent: 'codex',
                    agent_status: 'blocked',
                    usage_limit: { message: "You've hit your usage limit.", reset_text: '3:06 PM' },
                },
                {
                    pane_id: 'hc:p2',
                    workspace_id: 'w1',
                    tab_id: 't2',
                    agent: 'codex',
                    agent_status: 'blocked',
                    disconnected: { agent: 'codex', session_id: 's1', command: 'codex resume s1' },
                },
            ],
        });
        expect(ws[0].chats[0].status).toBe('usage_limited');
        expect(ws[0].chats[1].status).toBe('disconnected');
        expect(isFree(ws[0].chats[0])).toBe(false);
        expect(isFree(ws[0].chats[1])).toBe(false);
    });

    it('parses IANA timezone, relative duration, Retry-After, ISO reset times and detects billing exhaustion', () => {
        const now = Date.parse('2026-12-15T16:00:00Z');

        const iana = parseResetTime("You've hit your usage limit · resets 11:30am (America/Los_Angeles)", now);
        expect(iana.resetAt).toBe(Date.parse('2026-12-15T19:30:00Z'));

        const rel = parseResetTime('Rate limit exceeded; resets in 2h 15m', now);
        expect(rel.resetAt).toBe(now + (2 * 60 + 15) * 60_000);

        const raSec = parseResetTime('429 Too Many Requests\nRetry-After: 120', now);
        expect(raSec.resetAt).toBe(now + 120_000);

        const raHttp = parseResetTime('Retry-After: Wed, 16 Dec 2026 02:00:00 GMT', now);
        expect(raHttp.resetAt).toBe(Date.parse('2026-12-16T02:00:00Z'));

        const iso = parseResetTime('Quota resets at 2026-12-16T04:00:00Z', now);
        expect(iso.resetAt).toBe(Date.parse('2026-12-16T04:00:00Z'));

        expect(isBillingQuotaWithoutReset({ message: 'Insufficient quota: please check your billing' })).toBe(true);
        expect(isBillingQuotaWithoutReset({ message: 'Insufficient quota: please check your billing', reset_at: now + 60_000 })).toBe(false);
        expect(isBillingQuotaWithoutReset({ message: 'Rate limit exceeded' })).toBe(false);
        expect(usageLimitIncidentKey({ message: 'Limit hit', reset_at: now + 60_000 })).toMatch(/^at:/);
    });

    it('excludes snoozed panes from Live Activity blocked count', () => {
        const st = activityState({
            workspaces: [{ workspace_id: 'w1', label: 'alma' }],
            tabs: [
                { tab_id: 't1', workspace_id: 'w1', label: 'Snoozed' },
                { tab_id: 't2', workspace_id: 'w1', label: 'Working' },
            ],
            panes: [
                {
                    pane_id: 'p1',
                    workspace_id: 'w1',
                    tab_id: 't1',
                    agent: 'codex',
                    agent_status: 'blocked',
                    scheduled_resume: { send_at: 1800000000000 },
                },
                {
                    pane_id: 'p2',
                    workspace_id: 'w1',
                    tab_id: 't2',
                    agent: 'claude',
                    agent_status: 'working',
                },
            ],
        });
        expect(st.blocked).toBe(0);
        expect(st.working).toBe(1);
    });

    it('parses JSON resets_at / resets_in_seconds and clears usage limit after model switch (Discord: Taichi94)', () => {
        const now = Date.parse('2026-12-15T10:40:00Z');
        const raw =
            'magpie API error (429): {"eligible_promo":null,"plan_type":"plus","resets_at":1797652881,"resets_in_seconds":351075,"type":"usage_limit_reached"}';
        const parsed = parseResetTime(raw, now);
        expect(parsed.resetAt).toBe(1797652881 * 1000);
        expect(parsed.resetText).toContain('Dec 19');

        expect(parseResetTime('{"resets_in_seconds":3600}', now).resetAt).toBe(now + 3_600_000);
        expect(parseResetTime('{"resets_at":"2026-12-19T12:01:21Z"}', now).resetAt).toBe(Date.parse('2026-12-19T12:01:21Z'));
        expect(parseResetTime('{"retry_after_seconds":900}', now).resetAt).toBe(now + 900_000);

        const piLines = [
            JSON.stringify({ type: 'message', message: { role: 'user', content: 'work' } }),
            JSON.stringify({
                type: 'message',
                message: {
                    role: 'assistant',
                    stopReason: 'error',
                    errorMessage: 'magpie API error (429): {"resets_at":1797652881,"type":"usage_limit_reached"}',
                },
            }),
        ];
        expect(transcriptUsageLimit('pi', piLines, now)?.reset_at).toBe(1797652881 * 1000);
        expect(
            transcriptUsageLimit(
                'pi',
                [...piLines, JSON.stringify({ type: 'model_change', provider: 'magpie', modelId: 'workbuddy-ai/deepseek-v4.1-flash' })],
                now
            )
        ).toBeNull();

        const screenAfterSwitch = [
            'Error: magpie API error (429): {"type":"usage_limit_reached","resets_at":1797652881}',
            '',
            'Model: workbuddy-ai/deepseek-v4.1-flash',
            '────────',
            '> ',
        ].join('\n');
        expect(parseScreenUsageLimit(screenAfterSwitch, now)).toBeNull();
    });

    it('detects bare shell screens for stale blocked downgrade (Discord: jym)', () => {
        for (const s of ['user@host ~/work % ', 'PS C:\\Users\\joe\\proj> ', 'C:\\Users\\joe> ', '❯ ', '> ']) {
            expect(isBareShellScreen(s)).toBe(true);
        }
        for (const s of [
            '',
            '</div>',
            '● Done.\n──────────\n❯ \n──────────\n  ? for shortcuts',
            '• Ready\n\n› \n\n  gpt-5.4 · 100% left · ~/app',
            'Do you want to proceed?\n ❯ 1. Yes\n   2. No\n Esc to cancel',
        ]) {
            expect(isBareShellScreen(s)).toBe(false);
        }
    });

    it('detects fresh Codex /new screen and gates chatSessionLeft on explicit departure (Discord: xy)', () => {
        const freshBanner = [
            'OpenAI Codex (v0.172.0)',
            'model: gpt-5.4 · ~/work/app',
            '',
            '› Ask Codex to do anything',
            '',
            '  gpt-5.4 · 100% context left · ~/work/app',
        ].join('\n');
        expect(codexScreenShowsNewSession(freshBanner)).toBe(true);
        expect(codexScreenShowsNewSession('› \n\n  gpt-5.4 · 100% left · ~/work/app')).toBe(true);
        expect(codexScreenShowsNewSession('OpenAI Codex\n› hi\n• Done.\n\n› \n\n  gpt-5.4 · 95% left · ~/work/app')).toBe(false);

        expect(chatSessionLeft('codex', 'old', null, true)).toBe(false);
        expect(chatSessionLeft('codex', 'old', null, true, false)).toBe(false);
        expect(chatSessionLeft('codex', 'old', null, true, true)).toBe(true);
        expect(chatSessionLeft('codex', 'old', null, false, true)).toBe(false);
        expect(chatSessionLeft('codex', 'old', 'old', true, true)).toBe(false);
    });
});
