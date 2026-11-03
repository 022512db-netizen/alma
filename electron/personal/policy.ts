/**
 * The personal agent's rulebook, as pure functions.
 *
 * "Personal agent" = one long-lived main conversation (the phone's home
 * screen) plus everything that runs while the user is away: routines (cron),
 * work dispatched from the main conversation, and external messages routed
 * through it. This file decides, without touching the database:
 *
 *   - what a background run may do (per-category allow / ask / never),
 *   - which tool call belongs to which category,
 *   - how a finished run is reported back (a short conclusion),
 *   - how an inbound message is triaged (interrupt? new thread? existing?).
 *
 * Everything stateful lives in personalAgent.ts.
 */

export type PermissionMode = 'allow' | 'ask' | 'never';

/** What a background run can be asked to do, coarsest useful split. */
export type ActionCategory = 'web' | 'browser' | 'files' | 'send' | 'spend';

export const ACTION_CATEGORIES: ActionCategory[] = ['web', 'browser', 'files', 'send', 'spend'];

export const CATEGORY_LABELS: Record<ActionCategory, string> = {
    web: 'search and read the web',
    browser: 'use your browser',
    files: 'change files on this Mac',
    send: 'send messages or email as you',
    spend: 'buy, pay or book',
};

export interface PersonalSettings {
    /** The main conversation. Null until a client (the phone home) registers one. */
    threadId: string | null;
    /** Post a short conclusion into the main conversation when a background run ends. */
    reportResults: boolean;
    permissions: Record<ActionCategory, PermissionMode>;
    /** USD per local day for all background runs together; null = no cap. */
    dailyBudgetUsd: number | null;
    routing: {
        /** New mail goes through triage in the main conversation. */
        email: boolean;
        /** Telegram messages for the user that the bot does not answer itself (a stranger's DM, a group reply or @mention of the owner). */
        telegram: boolean;
        /** Mac notifications from other apps (needs Full Disk Access). */
        notifications: boolean;
        /** Bundle ids whose notifications never reach triage. */
        mutedApps: string[];
        /** Triage may start work on an inbound message (else it only files/notifies). */
        autoHandle: boolean;
    };
}

export const DEFAULT_PERSONAL_SETTINGS: PersonalSettings = {
    threadId: null,
    reportResults: true,
    permissions: { web: 'allow', browser: 'allow', files: 'allow', send: 'ask', spend: 'ask' },
    dailyBudgetUsd: 5,
    routing: { email: true, telegram: true, notifications: false, mutedApps: [], autoHandle: true },
};

const MODES: PermissionMode[] = ['allow', 'ask', 'never'];

/** Stored settings are user data from any client version: normalize every field. */
export function normalizePersonalSettings(raw: unknown): PersonalSettings {
    const r = (raw && typeof raw === 'object' ? raw : {}) as {
        permissions?: Record<string, unknown>;
        dailyBudgetUsd?: unknown;
        threadId?: unknown;
        reportResults?: unknown;
        routing?: { email?: unknown; telegram?: unknown; notifications?: unknown; mutedApps?: unknown; autoHandle?: unknown };
    };
    const d = DEFAULT_PERSONAL_SETTINGS;
    const permissions = { ...d.permissions };
    for (const c of ACTION_CATEGORIES) {
        const v = r.permissions?.[c];
        if (MODES.includes(v as PermissionMode)) permissions[c] = v as PermissionMode;
    }
    let budget: number | null = d.dailyBudgetUsd;
    if (r.dailyBudgetUsd === null) budget = null;
    else if (typeof r.dailyBudgetUsd === 'number' && Number.isFinite(r.dailyBudgetUsd) && r.dailyBudgetUsd >= 0) budget = r.dailyBudgetUsd;
    return {
        threadId: typeof r.threadId === 'string' && r.threadId ? r.threadId : null,
        reportResults: typeof r.reportResults === 'boolean' ? r.reportResults : d.reportResults,
        permissions,
        dailyBudgetUsd: budget,
        routing: {
            email: typeof r.routing?.email === 'boolean' ? r.routing.email : d.routing.email,
            telegram: typeof r.routing?.telegram === 'boolean' ? r.routing.telegram : d.routing.telegram,
            notifications: typeof r.routing?.notifications === 'boolean' ? r.routing.notifications : d.routing.notifications,
            mutedApps: Array.isArray(r.routing?.mutedApps)
                ? [...new Set(r.routing.mutedApps.filter((x): x is string => typeof x === 'string' && !!x.trim()).map(x => x.trim()))].slice(0, 200)
                : [...d.routing.mutedApps],
            autoHandle: typeof r.routing?.autoHandle === 'boolean' ? r.routing.autoHandle : d.routing.autoHandle,
        },
    };
}

// ── Classification ──────────────────────────────────────────────────────

/** A string property of a tool input, if it has one. */
export function stringField(input: unknown, key: string): string | undefined {
    if (!input || typeof input !== 'object') return undefined;
    const v = (input as Record<string, unknown>)[key];
    return typeof v === 'string' ? v : undefined;
}

/** Turn sources that are runs nobody is watching. */
export const BACKGROUND_SOURCES = new Set(['cron', 'heartbeat', 'dispatch', 'routed']);

export function isBackgroundSource(source: string | undefined | null): boolean {
    return !!source && BACKGROUND_SOURCES.has(source);
}

// Buttons whose click spends money or commits to a booking. Matched against
// the whole tool input, so a selector, a label or a typed value all count.
const SPEND_RE =
    /(place\s+(your\s+)?order|buy\s+now|complete\s+(the\s+)?(purchase|order|booking|payment)|confirm\s+(and\s+)?(pay|purchase|order|booking|payment)|pay\s+now|submit\s+(payment|order)|proceed\s+to\s+(payment|checkout)|\bcheckout\b|book\s+now|reserve\s+now|confirm\s+booking|下单|立即购买|提交订单|确认支付|立即支付|去支付|付款|确认预订|立即预订|确认购买)/i;

// Commands that put words in front of other people as the user.
const SEND_BASH_RE = new RegExp(
    [
        // alma's own channel commands: `alma telegram send …`, `alma email reply …`
        String.raw`\balma\s+(?:telegram|discord|feishu|lark|weixin|wechat|email|mail|slack|team|channel|channels|comms)\s+(?:[\w-]+\s+)?(?:send|reply|forward|post|dm|broadcast)\b`,
        String.raw`\balma\s+(?:dm|msg|broadcast)\b`,
        String.raw`\b(?:sendmail|mutt|msmtp)\b`,
        String.raw`(?:^|[;&|]\s*)mail\s+-s\b`,
        String.raw`\bosascript\b[\s\S]*\b(?:Messages|Mail)\b[\s\S]*\bsend\b`,
        String.raw`\bgh\s+(?:issue|pr)\s+(?:create|comment|review)\b`,
        String.raw`\bcurl\b[\s\S]*(?:api\.telegram\.org\/bot[^\s]*\/send|hooks\.slack\.com|discord(?:app)?\.com\/api\/webhooks|api\.sendgrid\.com|api\.mailgun\.net|api\.twilio\.com)`,
    ].join('|'),
    'i'
);

const BROWSER_BASH_RE = /\balma\s+(?:browser|iab|cdp|cu|cua)\b/i;
// Browser actions (as opposed to reading a page) where a spend can happen.
const BROWSER_ACT_BASH_RE = /\balma\s+(?:browser|iab|cdp)\s+(?:[\w-]+\s+)?(?:click|dom-click|type|dom-type|press|submit|eval|exec)\b/i;

const BROWSER_TOOL_RE = /^(Browser|ChromeRelay)/;
const BROWSER_ACT_TOOL_RE = /^(Browser|ChromeRelay)(Click|Type|Eval|Upload)$/;
const FILE_TOOLS = new Set(['Write', 'Edit', 'MultiEdit', 'NotebookEdit']);
const WEB_TOOLS = new Set(['WebSearch', 'WebFetch']);

/**
 * The categories one tool call touches, most sensitive first. A call can be
 * in several (a browser click on "Place order" is browser + spend).
 */
export function classifyToolCall(toolName: string, input: unknown): ActionCategory[] {
    const out: ActionCategory[] = [];
    const text = safeStringify(input);
    if (toolName === 'Bash') {
        const command = stringField(input, 'command') ?? text;
        if (BROWSER_ACT_BASH_RE.test(command) && SPEND_RE.test(command)) out.push('spend');
        if (SEND_BASH_RE.test(command)) out.push('send');
        if (BROWSER_BASH_RE.test(command)) out.push('browser');
        return out;
    }
    if (BROWSER_TOOL_RE.test(toolName)) {
        if (BROWSER_ACT_TOOL_RE.test(toolName) && SPEND_RE.test(text)) out.push('spend');
        out.push('browser');
        return out;
    }
    if (FILE_TOOLS.has(toolName)) out.push('files');
    if (WEB_TOOLS.has(toolName)) out.push('web');
    return out;
}

const ORDER: Record<PermissionMode, number> = { allow: 0, ask: 1, never: 2 };

/** The strictest rule among the categories a call touches. */
export function decide(
    categories: ActionCategory[],
    permissions: Record<ActionCategory, PermissionMode>
): { mode: PermissionMode; category: ActionCategory | null } {
    let best: { mode: PermissionMode; category: ActionCategory | null } = { mode: 'allow', category: null };
    for (const c of categories) {
        const mode = permissions[c] ?? 'allow';
        if (ORDER[mode] > ORDER[best.mode]) best = { mode, category: c };
    }
    return best;
}

/** A one-line, human-readable description of what the call was about to do. */
export function describeToolCall(toolName: string, input: unknown): string {
    if (toolName === 'Bash') {
        const command = stringField(input, 'command') ?? '';
        const description = stringField(input, 'description') ?? '';
        return clip(description ? `${description}: ${command}` : command, 400);
    }
    return clip(`${toolName} ${safeStringify(input)}`, 400);
}

// ── Prompt text ─────────────────────────────────────────────────────────

/** What every background run is told about its limits. */
export function backgroundRulesText(settings: PersonalSettings): string {
    const by = (mode: PermissionMode) => ACTION_CATEGORIES.filter(c => settings.permissions[c] === mode).map(c => CATEGORY_LABELS[c]);
    const lines = ['[Background run rules — the user is not watching this run]'];
    const allowed = by('allow');
    const ask = by('ask');
    const never = by('never');
    if (allowed.length) lines.push(`- You may: ${allowed.join('; ')}.`);
    if (ask.length)
        lines.push(
            `- Ask first: ${ask.join('; ')}. Such a step is held and sent to the user for approval; when that happens, stop and end your reply with what you were about to do. The run resumes by itself if they approve.`
        );
    if (never.length) lines.push(`- Never: ${never.join('; ')}.`);
    if (settings.dailyBudgetUsd != null) lines.push(`- Background runs share a budget of $${settings.dailyBudgetUsd.toFixed(2)} a day. Be economical.`);
    lines.push('- Start your final reply with a one- or two-sentence conclusion: it is what the user sees first.');
    return lines.join('\n');
}

/** Told on every turn of the main conversation. */
export function mainThreadContextText(settings: PersonalSettings, pending: { id: string; action: string; runTitle: string }[]): string {
    const lines = [
        "[Main conversation] This is the user's main conversation with you, their personal agent. Keep it light:",
        '- Do quick things here. For a job that needs more than a few steps (research, a build, a long browse, anything that runs a while), dispatch it to a work thread with `alma personal dispatch --title "<short title>" "<full task, with every detail it needs>"` and tell the user in one line that it is under way. Its conclusion is posted here when it finishes; do not wait for it.',
        '- Results of routines, dispatched work and external messages arrive here as short reports. `alma personal runs` lists background runs; `alma personal run <id>` shows one.',
    ];
    if (pending.length) {
        lines.push("- Waiting for the user's OK (if they agree or decline in words, run `alma personal approve <id>` or `alma personal deny <id>`):");
        for (const p of pending.slice(0, 5)) lines.push(`  - ${p.id}: ${p.runTitle} wants to ${p.action}`);
    }
    void settings;
    return lines.join('\n');
}

// ── Reports ─────────────────────────────────────────────────────────────

/** The conclusion of a run's final reply: its opening, at most ~360 chars. */
export function conclusionOf(text: string | null | undefined, max = 360): string {
    const t = (text ?? '').replace(/\r/g, '').trim();
    if (!t) return '';
    // Skip leading headings / rules: the conclusion is the first prose.
    const paragraphs = t
        .split(/\n\s*\n/)
        .map(p => p.trim())
        .filter(Boolean);
    const prose = paragraphs.find(p => !/^(#{1,6}\s|---+$|```)/.test(p)) ?? paragraphs[0] ?? '';
    const flat = prose
        .replace(/^#{1,6}\s+/gm, '')
        .replace(/\s+/g, ' ')
        .trim();
    return clip(flat, max);
}

// ── Inbound triage ──────────────────────────────────────────────────────

export interface InboundMessage {
    source: string;
    from?: string;
    subject?: string;
    text: string;
    url?: string;
    /** Same key → same thread (an email conversation, a chat). */
    threadKey?: string;
}

export type TriageAction = 'ignore' | 'notify' | 'new_thread' | 'existing_thread';

export interface TriageDecision {
    action: TriageAction;
    interrupt: boolean;
    threadId?: string;
    title?: string;
    summary: string;
    reason: string;
}

export interface TriageCandidate {
    id: string;
    title: string;
    updatedAt?: string;
}

/** Reply/forward prefixes are not part of an email conversation's identity. */
export function normalizeSubject(subject: string | undefined): string {
    return (subject ?? '')
        .replace(/^\s*((re|fw|fwd|aw|sv|回复|答复|转发)\s*(\[\d+\])?\s*[:：]\s*)+/i, '')
        .replace(/\s+/g, ' ')
        .trim()
        .toLowerCase();
}

export function inboundKey(m: InboundMessage): string {
    if (m.threadKey) return `${m.source}:${m.threadKey}`;
    return `${m.source}:${(m.from ?? '').toLowerCase()}:${normalizeSubject(m.subject)}`;
}

export function buildTriagePrompt(m: InboundMessage, candidates: TriageCandidate[], autoHandle: boolean): { system: string; prompt: string } {
    const system = [
        'You are the triage step of a personal agent. An external message just arrived for the user.',
        'Decide, for the user, whether it is worth interrupting them now and where it goes.',
        'Actions:',
        '- "ignore": newsletters, promotions, automated notices with nothing to do.',
        '- "notify": worth the user knowing, but there is nothing for the agent to work on.',
        autoHandle
            ? '- "new_thread": there is real work for the agent (draft a reply, research, schedule, follow up). Give a short title.\n- "existing_thread": it continues one of the listed conversations; give its id.'
            : '- (Starting work is switched off: use only ignore or notify.)',
        m.source === 'notification'
            ? 'This one is a notification another app showed on the Mac (the app is the sender); the user may already have seen it. Ignore chatter, promotions, progress and status pings; pass on only what they would regret missing or what the agent can act on.'
            : '',
        'interrupt=true only when the user would want to know right now: a real person waiting on them, money, security, travel changes, deadlines today. Most messages are false.',
        'Reply with JSON only: {"action": "...", "interrupt": true|false, "threadId": "...", "title": "...", "summary": "<one sentence, in the language of the message>", "reason": "<few words>"}',
    ]
        .filter(Boolean)
        .join('\n');
    const lines = [
        `Source: ${m.source}`,
        m.from ? `From: ${m.from}` : '',
        m.subject ? `Subject: ${m.subject}` : '',
        '',
        clip(m.text, 4000),
        '',
        candidates.length ? 'Open conversations:' : 'No open conversations.',
        ...candidates.slice(0, 20).map(c => `- ${c.id}: ${c.title}`),
    ];
    return { system, prompt: lines.filter((l, i) => l !== '' || i > 0).join('\n') };
}

export function parseTriage(text: string | null | undefined, candidates: TriageCandidate[], autoHandle: boolean): TriageDecision | null {
    if (!text) return null;
    const match = text.match(/\{[\s\S]*\}/);
    if (!match) return null;
    let j: Record<string, unknown>;
    try {
        const parsed: unknown = JSON.parse(match[0]);
        if (!parsed || typeof parsed !== 'object') return null;
        j = parsed as Record<string, unknown>;
    } catch {
        return null;
    }
    const actions: TriageAction[] = ['ignore', 'notify', 'new_thread', 'existing_thread'];
    let action: TriageAction = actions.includes(j.action as TriageAction) ? (j.action as TriageAction) : 'notify';
    let threadId = typeof j.threadId === 'string' ? j.threadId : undefined;
    if (action === 'existing_thread' && !candidates.some(c => c.id === threadId)) action = 'new_thread';
    if (!autoHandle && (action === 'new_thread' || action === 'existing_thread')) action = 'notify';
    if (action !== 'existing_thread') threadId = undefined;
    return {
        action,
        interrupt: j.interrupt === true,
        threadId,
        title: typeof j.title === 'string' && j.title.trim() ? clip(j.title.trim(), 80) : undefined,
        summary: typeof j.summary === 'string' ? clip(j.summary.trim(), 300) : '',
        reason: typeof j.reason === 'string' ? clip(j.reason.trim(), 120) : '',
    };
}

/** Without a model: file it, and only real-looking personal mail gets a heads-up. */
export function fallbackTriage(m: InboundMessage): TriageDecision {
    // The Mac already showed it; without a model to judge it, saying it again is noise.
    if (m.source === 'notification') {
        return { action: 'ignore', interrupt: false, summary: clip(m.subject || conclusionOf(m.text, 160), 200), reason: 'already shown on the Mac' };
    }
    const bulk = /(no-?reply|newsletter|notifications?@|mailer-daemon|marketing|digest|unsubscribe)/i.test(`${m.from ?? ''} ${m.text.slice(-600)}`);
    return {
        action: bulk ? 'ignore' : 'notify',
        interrupt: false,
        summary: clip(m.subject || conclusionOf(m.text, 160) || 'New message', 200),
        reason: bulk ? 'looks automated' : 'no triage model',
    };
}

// ── Budget ──────────────────────────────────────────────────────────────

/** Local calendar day, the unit a daily budget is counted in. */
export function localDay(d = new Date()): string {
    const y = d.getFullYear();
    const m = String(d.getMonth() + 1).padStart(2, '0');
    const day = String(d.getDate()).padStart(2, '0');
    return `${y}-${m}-${day}`;
}

export function overBudget(spentToday: number, budget: number | null): boolean {
    return budget != null && spentToday >= budget;
}

// ── helpers ─────────────────────────────────────────────────────────────

export function clip(s: string, max: number): string {
    return s.length > max ? s.slice(0, max - 1).trimEnd() + '…' : s;
}

function safeStringify(v: unknown): string {
    try {
        return typeof v === 'string' ? v : (JSON.stringify(v) ?? '');
    } catch {
        return '';
    }
}
