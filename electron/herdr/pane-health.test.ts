import { describe, expect, it } from 'vitest';
import { parseScreenDisconnected, parseScreenUsageLimit, transcriptUsageLimit } from './pane-health';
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
        const screen = [
            '› explain how usage limit works',
            'We detect usage limit errors and schedule automatic recovery.',
            '› ',
        ].join('\n');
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
});
