/**
 * The activity-recorder context of a chat turn: the "Activity Recorder
 * context injection" block of prepareTurnRequest (the user's typed input,
 * whether it is a bare greeting, and for a greeting the recent-activity
 * digest plus the personalization hint) and the static capability hint the
 * system prompt carries.
 *
 * go-bridge(turnactivity): the Go server computes the same result from the
 * shared SQLite file; POST /__alma_go/turn/activity answers
 * {"result": TurnActivity} or {"fallback": reason}, and on a fallback (or a
 * failed request) this file's own computeTurnActivity runs. Whether the
 * store exists and the recorder is enabled stay the caller's checks, and the
 * embedder's semantic path for a non-greeting stays in Node (the embedder
 * is Node memory). Text with a lone surrogate never leaves Node.
 * ALMA_NODE_TURN_ACTIVITY=1 (on the Go server) keeps it all here.
 */

import type { ActivityStore } from './services/activityStore';
import { getRecentDigest, renderCapabilityHint } from './services/activityContext';

export interface TurnActivity {
    userInput: string;
    greeting: boolean;
    /** For a greeting with recent activity: the digest and the hint. */
    digest: string | null;
    hint: string | null;
    capabilityHint: string;
}

let goServer: { base: string; secret: string } | null = null;

export function useGoTurnActivity(base: string, secret: string): void {
    goServer = base && secret ? { base, secret } : null;
}

/**
 * Heuristic for short social messages where the user isn't asking a real
 * question — used to decide whether to inject "what you were just doing"
 * context so Alma can personalize the greeting instead of replying with a
 * generic "Hi! How can I help?".
 */
const GREETING_PATTERNS: RegExp[] = [
    /^(hi+|hello+|hey+|yo+|sup|hola|halo|howdy|aloha)[\s!.,~?]*$/i,
    /^(good\s+(morning|afternoon|evening|night)|morning|afternoon|evening)[\s!.,~?]*$/i,
    /^(你好|您好|嗨|哈喽|哈罗|早|早啊|早安|早上好|中午好|下午好|晚上好|晚安|喂|喵|在吗|在不|hi呀|hi啊)[\s!?。，~]*$/i,
    /^(おはよう|こんにちは|こんばんは|やあ|もしもし|ハロー)[\s!?。、~]*$/i,
    /^(안녕|안녕하세요)[\s!?~]*$/i,
];

export function looksLikeGreeting(text: string): boolean {
    const t = text.trim();
    if (t.length === 0 || t.length > 30) return false;
    return GREETING_PATTERNS.some(p => p.test(t));
}

type WirePart = { type: string | null; text: string | null };

/** The last user message's content as the wire carries it (null without one). */
function lastUserContent(messages: ReadonlyArray<{ role: string; content: unknown }>): string | WirePart[] | null {
    for (let i = messages.length - 1; i >= 0; i--) {
        const msg = messages[i];
        if (msg.role !== 'user') continue;
        if (typeof msg.content === 'string') return msg.content;
        if (Array.isArray(msg.content)) {
            return msg.content.map((p: any) => ({
                type: typeof p?.type === 'string' ? p.type : null,
                text: typeof p?.text === 'string' ? p.text : null,
            }));
        }
        return [];
    }
    return null;
}

const LONE_SURROGATE = /[\ud800-\udbff](?![\udc00-\udfff])|(?<![\ud800-\udbff])[\udc00-\udfff]/;

function wireExact(content: string | WirePart[] | null): boolean {
    if (content === null) return true;
    if (typeof content === 'string') return !LONE_SURROGATE.test(content);
    return content.every(p => (p.type === null || !LONE_SURROGATE.test(p.type)) && (p.text === null || !LONE_SURROGATE.test(p.text)));
}

export async function buildTurnActivity(
    messages: ReadonlyArray<{ role: string; content: unknown }>,
    store: ActivityStore
): Promise<TurnActivity> {
    const server = goServer;
    const lastUser = lastUserContent(messages);
    if (server && wireExact(lastUser)) {
        try {
            const res = await fetch(server.base + '/__alma_go/turn/activity', {
                method: 'POST',
                headers: { 'Content-Type': 'application/json', 'X-Alma-Go-Secret': server.secret },
                body: JSON.stringify({ lastUser }),
            });
            if (!res.ok) throw new Error(`HTTP ${res.status}`);
            const body = (await res.json()) as { result?: TurnActivity; fallback?: string };
            if (body.result) return body.result;
            console.warn('[GoTurnActivity] fallback:', body.fallback);
        } catch (err) {
            console.warn('[GoTurnActivity] bridge failed:', err instanceof Error ? err.message : err);
        }
    }
    return computeTurnActivity(lastUser, store);
}

/** Node's own computation (moved verbatim from prepareTurnRequest). */
export function computeTurnActivity(lastUser: string | WirePart[] | null, store: ActivityStore): TurnActivity {
    // Extract the user's *actual typed input*. The chat pipeline
    // wraps the message with prepended context (Relevant Memories
    // injected as part[0]) and appended system guidelines (after
    // a `\n\n##` heading inside the same text part). The real user
    // payload is the head of the LAST text part, before the first
    // markdown-heading separator.
    let userInput = '';
    if (lastUser !== null) {
        let raw = '';
        if (typeof lastUser === 'string') {
            raw = lastUser;
        } else {
            const textParts = lastUser.filter(p => p.type === 'text' && typeof p.text === 'string').map(p => p.text as string);
            raw = textParts.length > 0 ? textParts[textParts.length - 1] : '';
        }
        // Cut at the first markdown-heading / horizontal-rule
        // separator — that's where system suffixes start.
        const cutoffMatch = raw.match(/\n\n(?:##\s|---\s*$)/m);
        userInput = (cutoffMatch ? raw.slice(0, cutoffMatch.index) : raw).trim();
    }
    const greeting = looksLikeGreeting(userInput);
    const out: TurnActivity = { userInput, greeting, digest: null, hint: null, capabilityHint: renderCapabilityHint() };
    if (!greeting) return out;
    // Greeting path: inject recent digest + personalization instruction.
    const digest = getRecentDigest(store, {
        lookbackMs: 48 * 60 * 60 * 1000,
        maxAnalyzed: 5,
        maxChars: 900,
    });
    if (digest) {
        out.digest = digest;
        out.hint = [
            '## ⚠️ MANDATORY: Personalize this greeting reply',
            '',
            `The user just said "${userInput.slice(0, 60)}" — a bare greeting with no question. They are NOT asking for help. Your job is to make the reply feel like an actual friend who knows what they've been doing, NOT a generic assistant.`,
            '',
            '**Hard rules — do NOT violate any of these:**',
            '1. You MUST reference at least ONE specific thing from the "Recent activity context" above (a project name, app, PR, topic, or what they just shipped). Be concrete — name the thing.',
            '2. You MUST NOT use any of these phrases or anything similar: "How can I help?", "What can I help you with?", "What can I do for you?", "How may I assist?".',
            '3. Keep the reply to 1–2 sentences. Warm, natural, slightly playful is fine. No lists, no headers, no asking what they need.',
            '4. Do NOT recap or summarize what they did. Pick ONE thread and react to it like a friend would (curiosity, a tease, a "still on X?" — your call).',
            '',
            'If the recent activity context is empty/sparse, then and only then a brief warm greeting is acceptable — but never the generic "How can I help?" pattern.',
        ].join('\n');
    }
    return out;
}
