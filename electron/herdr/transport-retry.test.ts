import { describe, expect, it } from 'vitest';
import { HerdrTransportRetries, MAX_TRANSPORT_RETRIES, TRANSPORT_RETRY_DELAYS_MS, retryableTransportError, stopBrief } from './watch';

// Claude Code's own words when a turn is cut off (from real transcripts).
const RETRYABLE = [
    'API Error: Connection dropped (ECONNRESET). Check the proxy set in HTTPS_PROXY, then try again.',
    'API Error: Connection dropped (ECONNRESET). A VPN, firewall, or security software can cause this. Check those or switch networks, then try again.',
    'API Error: Connection dropped (ECONNRESET)',
    'API Error: The response stopped arriving. The response above may be incomplete.',
    'API Error: Connection lost mid-response. The response above may be incomplete.',
    'API Error: Server error mid-response. The response above may be incomplete.',
    "API Error: Can't reach the API server — check your internet or DNS (ENOTFOUND)",
    'API Error: connect ECONNREFUSED 127.0.0.1:7890',
    'API Error: socket hang up',
    'API Error: 502 Bad Gateway',
    'API Error: 503 {"type":"error","error":{"type":"api_error","message":"Service Unavailable"}}',
    'API Error: 504 Gateway Timeout',
    'API Error: 529 {"type":"error","error":{"type":"overloaded_error","message":"Overloaded"}}',
    'API Error: Request timed out.',
    'stream disconnected before completion: error sending request for url (https://api.openai.com/v1/responses)',
    'Error: socket hang up',
];

// Stops a retry can't fix, and real replies that only mention such words.
const NOT_RETRYABLE = [
    null,
    '',
    'Please run /login · API Error: 403 Request not allowed',
    'Login expired · Please run /login',
    'Not logged in · Please run /login',
    "You've hit your weekly limit · resets 2pm (Asia/Shanghai)",
    "API Error: Your account can't receive replies from Claude right now.",
    "API Error: Request blocked before it reached Anthropic's API (HTTP 403) · the network this request came from isn't allowed",
    'API Error: 429 rate_limit_error',
    'API Error: 400 {"type":"error","error":{"type":"invalid_request_error","message":"prompt is too long"}}',
    'Prompt is too long',
    'Fixed the ECONNRESET handling in the proxy and pushed it.',
    '已修好：502 是 nginx 的超时配置，改完重新部署了。',
    'The 503s came from the health check; merged and released as v1.2.3.',
    `API Error: Connection dropped (ECONNRESET). ${'x'.repeat(500)}`,
];

describe('retryableTransportError', () => {
    it.each(RETRYABLE)('retries %s', text => expect(retryableTransportError(text)).toBe(text));
    it.each(NOT_RETRYABLE)('leaves %s', text => expect(retryableTransportError(text)).toBeNull());
});

const ECONNRESET = RETRYABLE[0];

describe('HerdrTransportRetries', () => {
    it('waits 2s, 5s, 15s, 30s, 60s, then gives up with the last error', () => {
        expect(TRANSPORT_RETRY_DELAYS_MS).toEqual([2_000, 5_000, 15_000, 30_000, 60_000]);
        expect(MAX_TRANSPORT_RETRIES).toBe(5);
        const r = new HerdrTransportRetries();
        const steps = [];
        for (let i = 0; i < 5; i++) steps.push(r.onStop('p1', i === 4 ? RETRYABLE[3] : ECONNRESET));
        expect(steps).toEqual(
            TRANSPORT_RETRY_DELAYS_MS.map((delayMs, i) => ({ retry: { attempt: i + 1, delayMs, error: i === 4 ? RETRYABLE[3] : ECONNRESET } }))
        );
        expect(r.attempts('p1')).toBe(5);
        expect(r.onStop('p1', RETRYABLE[4])).toEqual({ giveUp: { error: RETRYABLE[4], retries: 5 } });
        // Given up and told: a later drop starts a fresh round.
        expect(r.attempts('p1')).toBe(0);
        expect(r.onStop('p1', ECONNRESET)).toEqual({ retry: { attempt: 1, delayMs: 2_000, error: ECONNRESET } });
    });

    it('starts again once a retry took, and counts each chat on its own', () => {
        const r = new HerdrTransportRetries();
        r.onStop('p1', ECONNRESET);
        r.onStop('p1', ECONNRESET);
        expect(r.onStop('p2', ECONNRESET)).toEqual({ retry: { attempt: 1, delayMs: 2_000, error: ECONNRESET } });
        expect(r.onStop('p1', 'Merged and released as v0.4.1245.')).toBeNull();
        expect(r.attempts('p1')).toBe(0);
        expect(r.onStop('p1', ECONNRESET)).toEqual({ retry: { attempt: 1, delayMs: 2_000, error: ECONNRESET } });
        expect(r.attempts('p2')).toBe(1);
    });

    it('a chat cut off twice by ECONNRESET is sent 继续 twice and finishes, nobody told', () => {
        // What HerdrService.taskStopped does with each stop, against a chat
        // whose first two turns are cut off and whose third finishes.
        const turns = [ECONNRESET, RETRYABLE[3], 'Merged into main and released as v0.4.1245; the release checks out.'];
        const r = new HerdrTransportRetries();
        const sent: { text: string; afterMs: number }[] = [];
        const told: unknown[] = [];
        let clock = 0;
        for (let turn = 0; turn < turns.length; turn++) {
            const step = r.onStop('w1:p3', turns[turn]);
            if (step && 'retry' in step) {
                clock += step.retry.delayMs;
                sent.push({ text: '继续', afterMs: step.retry.delayMs });
                continue;
            }
            told.push(step ? step.giveUp : turns[turn]);
        }
        expect(sent).toEqual([
            { text: '继续', afterMs: 2_000 },
            { text: '继续', afterMs: 5_000 },
        ]);
        expect(clock).toBe(7_000);
        // Only the finished turn reaches the personal agent, as an ordinary stop.
        expect(told).toEqual([turns[2]]);
    });
});

describe('stopBrief after the retries', () => {
    it('tells the personal agent not to resend and to tell the user the last error', () => {
        const brief = stopBrief({
            watch: { paneId: 'w1:p3', threadId: 'main', task: 'Release it', workspace: 'alma', agent: 'claude', stops: 1, startedAt: 0 },
            status: 'done',
            lastReply: ECONNRESET,
            question: null,
            prompt: null,
            transportError: { error: ECONNRESET, retries: 5 },
        });
        expect(brief).toContain('sent "继续" 5 times');
        expect(brief).toContain('2s, 5s, 15s, 30s, 60s');
        expect(brief).toContain('Do not send it "继续" again');
        expect(brief).toContain(`with the last error: ${ECONNRESET}`);
    });

    it('says nothing of retries for an ordinary stop', () => {
        const brief = stopBrief({
            watch: { paneId: 'w1:p3', threadId: 'main', task: 'Release it', workspace: 'alma', agent: 'claude', stops: 1, startedAt: 0 },
            status: 'done',
            lastReply: 'Released.',
            question: null,
            prompt: null,
        });
        expect(brief).not.toContain('继续');
    });
});
