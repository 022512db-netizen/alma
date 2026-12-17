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
    parseUsageLimitText,
    parseUsageLimitWindowKind,
    resumeBackoffSchedule,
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

    it('ignores Codex 100% subscription window when credits are available or a turn completed normally (Discord: wawaa)', () => {
        const now = Date.parse('2026-12-16T09:02:00Z');
        const resetsAt = 1797907322; // 2026-12-22T02:42:02Z

        // 1. Weekly plan at 100% while Codex runs normally on credits.
        const onCredits = [
            JSON.stringify({ type: 'event_msg', payload: { type: 'task_started' } }),
            JSON.stringify({ type: 'response_item', payload: { type: 'message', role: 'assistant', content: [{ type: 'output_text', text: 'Done.' }] } }),
            JSON.stringify({
                type: 'event_msg',
                payload: {
                    type: 'token_count',
                    rate_limits: {
                        primary: { used_percent: 100, window_minutes: 10080, resets_at: resetsAt },
                        credits: { has_credits: true, unlimited: false, balance: '62500.0000000000' },
                        rate_limit_reached_type: null,
                        spend_control_reached: null,
                    },
                },
            }),
            JSON.stringify({ type: 'event_msg', payload: { type: 'task_complete', last_agent_message: null } }),
        ];
        expect(transcriptUsageLimit('codex', onCredits, now)).toBeNull();

        // 2. Even an aborted turn on credits (non-limit error or user Esc interrupt) must not trigger usage_limit.
        const creditsAborted = [
            JSON.stringify({ type: 'event_msg', payload: { type: 'task_started' } }),
            JSON.stringify({
                type: 'event_msg',
                payload: {
                    type: 'token_count',
                    rate_limits: {
                        secondary: { used_percent: 100, resets_at: resetsAt },
                        credits: { has_credits: true, unlimited: false, balance: '12.50' },
                        rate_limit_reached_type: null,
                    },
                },
            }),
            JSON.stringify({ type: 'event_msg', payload: { type: 'turn_aborted', reason: 'error' } }),
        ];
        expect(transcriptUsageLimit('codex', creditsAborted, now)).toBeNull();

        const userInterrupted = [
            JSON.stringify({ type: 'event_msg', payload: { type: 'task_started' } }),
            JSON.stringify({
                type: 'event_msg',
                payload: { type: 'token_count', rate_limits: { primary: { used_percent: 100, resets_at: resetsAt } } },
            }),
            JSON.stringify({ type: 'event_msg', payload: { type: 'turn_aborted', reason: 'interrupted' } }),
        ];
        expect(transcriptUsageLimit('codex', userInterrupted, now)).toBeNull();

        // 3. Normal completed turn that delivered an assistant answer (even without credits field) must not snooze.
        const completedWithoutCreditsField = [
            JSON.stringify({ type: 'event_msg', payload: { type: 'task_started' } }),
            JSON.stringify({ type: 'response_item', payload: { type: 'message', role: 'assistant', content: [{ type: 'output_text', text: 'All set.' }] } }),
            JSON.stringify({
                type: 'event_msg',
                payload: { type: 'token_count', rate_limits: { primary: { used_percent: 100, resets_at: resetsAt } } },
            }),
            JSON.stringify({ type: 'event_msg', payload: { type: 'task_complete', last_agent_message: null } }),
        ];
        expect(transcriptUsageLimit('codex', completedWithoutCreditsField, now)).toBeNull();

        // 4. Credits depleted (balance "0.00") + aborted turn DOES trigger usage_limit.
        const creditsDepleted = [
            JSON.stringify({ type: 'event_msg', payload: { type: 'task_started' } }),
            JSON.stringify({
                type: 'event_msg',
                payload: {
                    type: 'token_count',
                    rate_limits: {
                        primary: { used_percent: 100, resets_at: resetsAt },
                        credits: { has_credits: true, unlimited: false, balance: '0.00' },
                    },
                },
            }),
            JSON.stringify({ type: 'event_msg', payload: { type: 'turn_aborted', reason: 'error' } }),
        ];
        expect(transcriptUsageLimit('codex', creditsDepleted, now)?.reset_at).toBe(resetsAt * 1000);

        // 5. Explicit rate_limit_reached_type still triggers even if credits object is present.
        const explicitLimit = [
            JSON.stringify({ type: 'event_msg', payload: { type: 'task_started' } }),
            JSON.stringify({
                type: 'event_msg',
                payload: {
                    type: 'token_count',
                    rate_limits: {
                        primary: { used_percent: 100, resets_at: resetsAt },
                        credits: { has_credits: true, unlimited: false, balance: '5.00' },
                        rate_limit_reached_type: 'workspace_member_usage_limit_reached',
                    },
                },
            }),
            JSON.stringify({ type: 'event_msg', payload: { type: 'task_complete', last_agent_message: null } }),
        ];
        expect(transcriptUsageLimit('codex', explicitLimit, now)?.reset_at).toBe(resetsAt * 1000);

        // 6. Real usage limit without credits and without assistant response still triggers.
        const realLimitNoAssistant = [
            JSON.stringify({ type: 'event_msg', payload: { type: 'task_started' } }),
            JSON.stringify({
                type: 'event_msg',
                payload: { type: 'token_count', rate_limits: { primary: { used_percent: 100, resets_at: resetsAt } } },
            }),
            JSON.stringify({ type: 'event_msg', payload: { type: 'task_complete', last_agent_message: null } }),
        ];
        expect(transcriptUsageLimit('codex', realLimitNoAssistant, now)?.reset_at).toBe(resetsAt * 1000);
    });

    it('parses chumyin 429 formats, multi-day durations, window_kind, and multi-window selection', () => {
        const now = Date.parse('2026-12-17T03:45:00Z');
        const wantAt = Date.parse('2026-12-19T23:00:00Z');

        const raw =
            "API Error: Request rejected (429) · mini-magpie: Claude Code: You've hit your weekly limit · resets Dec 19 at 3pm (America/Los_Angeles) (out of its allowance: not asked again before Dec 19 15:00 UTC-8) (HTTP 429, rate_limit_error)";
        const ul = parseUsageLimitText(raw, now, true);
        expect(ul?.reset_at).toBe(wantAt);
        expect(ul?.window_kind).toBe('weekly');

        // Standalone "out of its allowance" + "not asked again before".
        const allowance = parseUsageLimitText('(out of its allowance: not asked again before Dec 19 15:00 UTC-8)', now, false);
        expect(allowance?.reset_at).toBe(wantAt);

        // Month-day with "at" and "available again".
        expect(parseResetTime('resets Dec 19, at 3:30pm (UTC-8)', now).resetAt).toBe(Date.parse('2026-12-19T23:30:00Z'));
        expect(parseResetTime('available again on Dec 19 at 15:00 UTC-8', now).resetAt).toBe(wantAt);

        // Relative durations with days and Retry-After with days.
        const relDays = parseResetTime('resets in 4d 3h 20m', now);
        expect(relDays.resetAt).toBe(now + ((4 * 24 + 3) * 60 + 20) * 60_000);
        expect(relDays.resetText).toContain('Dec 21');
        expect(parseResetTime('resets in 2 days', now).resetAt).toBe(now + 48 * 3_600_000);
        expect(parseResetTime('Retry-After: 2d', now).resetAt).toBe(now + 48 * 3_600_000);
        expect(parseResetTime('resets in 10 months', now).resetAt).toBeUndefined();

        // Multi-timestamp picks latest.
        const multi = parseUsageLimitText("You've hit your 5-hour limit (resets in 2h) and weekly limit · resets Dec 19 at 3pm (America/Los_Angeles)", now, true);
        expect(multi?.reset_at).toBe(wantAt);
        expect(multi?.window_kind).toBe('weekly');

        // Recently expired month-day stays expired; year-end Dec->Jan rolls forward.
        expect(parseResetTime('resets Dec 16 at 3pm UTC', now).resetAt).toBe(Date.parse('2026-12-16T15:00:00Z'));
        expect(parseResetTime('resets Jan 2 at 3pm UTC', Date.parse('2026-12-28T10:00:00Z')).resetAt).toBe(Date.parse('2027-01-02T15:00:00Z'));
        expect(parseResetTime('resets Dec 30 at 3pm UTC', Date.parse('2027-01-02T10:00:00Z')).resetAt).toBe(Date.parse('2026-12-30T15:00:00Z'));

        // Expired JSON resets_at is preserved.
        const expiredSec = Math.floor((now - 2 * 3_600_000) / 1000);
        expect(parseResetTime(`{"resets_at":${expiredSec}}`, now).resetAt).toBe(expiredSec * 1000);

        // Window kind precedence, backoff schedule, and incident key normalization.
        expect(parseUsageLimitWindowKind('5-hour, daily, weekly, monthly limit')).toBe('monthly');
        expect(parseUsageLimitWindowKind('Rate limit exceeded, resets in 4d 5h')).toBeUndefined();
        expect(resumeBackoffSchedule('monthly')).toEqual([6 * 3_600_000, 12 * 3_600_000, 24 * 3_600_000]);
        expect(resumeBackoffSchedule('weekly')).toEqual([2 * 3_600_000, 6 * 3_600_000, 12 * 3_600_000]);
        expect(resumeBackoffSchedule('daily')).toEqual([30 * 60_000, 2 * 3_600_000, 6 * 3_600_000]);
        expect(usageLimitIncidentKey({ message: 'Rate   limit\n  exceeded ' })).toBe('msg:rate limit exceeded');

        // Codex & Claude multi-window selection picks latest resets_at + window_kind.
        const fiveH = Math.floor((now + 3 * 3_600_000) / 1000);
        const weekly = Math.floor((now + 4 * 24 * 3_600_000) / 1000);
        const codexLines = [
            JSON.stringify({ type: 'event_msg', payload: { type: 'task_started' } }),
            JSON.stringify({
                type: 'event_msg',
                payload: {
                    type: 'token_count',
                    rate_limits: {
                        primary: { used_percent: 100, window_minutes: 300, resets_at: fiveH },
                        secondary: { used_percent: 100, window_minutes: 10080, resets_at: weekly },
                    },
                },
            }),
            JSON.stringify({ type: 'event_msg', payload: { type: 'turn_aborted', reason: 'error' } }),
        ];
        const codexMulti = transcriptUsageLimit('codex', codexLines, now);
        expect(codexMulti?.reset_at).toBe(weekly * 1000);
        expect(codexMulti?.window_kind).toBe('weekly');
        expect(codexMulti?.reset_text).toContain('Dec 21');

        const claudeLines = [
            JSON.stringify({ type: 'user', message: { role: 'user', content: 'work' } }),
            JSON.stringify({
                type: 'assistant',
                isApiErrorMessage: true,
                apiError: 'usage_limit_reached',
                apiErrorStatus: 429,
                quotaLimits: {
                    fiveHour: { status: 'rejected', resetsAt: fiveH, rateLimitType: 'five_hour' },
                    sevenDay: { status: 'rejected', resetsAt: weekly, rateLimitType: 'seven_day' },
                },
                message: {
                    model: '<synthetic>',
                    role: 'assistant',
                    content: [{ type: 'text', text: "You've hit your usage limit" }],
                },
            }),
        ];
        const claudeMulti = transcriptUsageLimit('claude', claudeLines, now);
        expect(claudeMulti?.reset_at).toBe(weekly * 1000);
        expect(claudeMulti?.window_kind).toBe('weekly');
    });
});
