/**
 * Activity Context Service
 *
 * Renders a short, LLM-friendly digest of recent user activity. Used to:
 *   1. Inject into Chat system prompts so Alma knows "what the user was just doing".
 *   2. Answer on-demand via CLI (alma activity digest) / agent tool (Bash wrapper).
 *
 * Design priorities:
 *   - Cheap: pure DB reads, no LLM calls.
 *   - Bounded: hard cap on lines / chars so it never bloats the system prompt.
 *   - Truthful: no speculation; analysis titles / descriptions are already
 *     LLM-vetted, we just aggregate them.
 */

import type { ActivityStore, ActivitySessionRow } from './activityStore';

export interface DigestOptions {
    /** Look this far back (ms) — default 2h */
    lookbackMs?: number;
    /** Max analyzed sessions included — default 8 */
    maxAnalyzed?: number;
    /** Include the currently open session if any — default true */
    includeOpen?: boolean;
    /** Cap the total character count of the rendered digest — default 1200 */
    maxChars?: number;
}

const DEFAULTS: Required<DigestOptions> = {
    lookbackMs: 2 * 60 * 60 * 1000,
    maxAnalyzed: 8,
    includeOpen: true,
    maxChars: 1200,
};

export interface RecentActivitySnapshot {
    now: number;
    activeSession: ActivitySessionRow | null;
    recentAnalyzed: ActivitySessionRow[];
    todayTotalActiveMs: number;
    todaySessionCount: number;
    topApps: Array<{ app: string; durationMs: number }>;
}

// ── Core ──────────────────────────────────────────────────

export function buildRecentActivitySnapshot(store: ActivityStore, opts: DigestOptions = {}): RecentActivitySnapshot {
    const o = { ...DEFAULTS, ...opts };
    const now = Date.now();
    const since = now - o.lookbackMs;

    // Open (active) session first
    const open = store.listOpenSessions();
    const activeSession = o.includeOpen && open.length > 0 ? open[0] : null;

    // Recent analyzed (worth) sessions — skip not_worth / failed / pending
    const allRecent = store.listSessions({ since, limit: 200 });
    const recentAnalyzed = allRecent.filter(s => s.analysisStatus === 'analyzed' && s.analysisTitle).slice(0, o.maxAnalyzed);

    // Today's totals (from 00:00 local to now)
    const startOfDay = new Date();
    startOfDay.setHours(0, 0, 0, 0);
    const todaySessions = store.listSessions({ since: startOfDay.getTime(), limit: 500 });
    let todayTotalActiveMs = 0;
    const appDur = new Map<string, number>();
    for (const s of todaySessions) {
        const d = s.durationMs ?? (s.endedAt ? s.endedAt - s.startedAt : 0);
        todayTotalActiveMs += Math.max(0, d);
        const perApp = store.perAppDurationsForSession(s.id);
        if (perApp.size > 0) {
            for (const [app, ms] of perApp) {
                appDur.set(app, (appDur.get(app) ?? 0) + ms);
            }
        }
    }
    const topApps = [...appDur.entries()]
        .map(([app, durationMs]) => ({ app, durationMs: Math.round(durationMs) }))
        .sort((a, b) => b.durationMs - a.durationMs)
        .slice(0, 5);

    return {
        now,
        activeSession,
        recentAnalyzed,
        todayTotalActiveMs,
        todaySessionCount: todaySessions.length,
        topApps,
    };
}

// ── Rendering ─────────────────────────────────────────────

export function renderDigestMarkdown(snap: RecentActivitySnapshot, opts: DigestOptions = {}): string {
    const o = { ...DEFAULTS, ...opts };
    const lines: string[] = [];
    lines.push('## Recent activity context');

    if (snap.activeSession) {
        const s = snap.activeSession;
        const dur = Math.round((snap.now - s.startedAt) / 60000);
        const apps = s.appNames.slice(0, 3).join(', ') || '(unknown)';
        lines.push(`- Currently active: ${apps} (${dur} min, ${s.eventCount} events, ${s.snapshotCount} snapshots)`);
    }

    if (snap.todayTotalActiveMs > 0) {
        const mins = Math.round(snap.todayTotalActiveMs / 60000);
        const topApps = snap.topApps
            .slice(0, 3)
            .map(a => `${a.app} (${Math.round(a.durationMs / 60000)}m)`)
            .join(', ');
        lines.push(`- Today so far: ${mins} min across ${snap.todaySessionCount} sessions${topApps ? ` — top: ${topApps}` : ''}`);
    }

    if (snap.recentAnalyzed.length > 0) {
        lines.push(`- Recent sessions (last ${Math.round(o.lookbackMs / 60000)} min):`);
        for (const s of snap.recentAnalyzed) {
            const when = relativeMinutes(snap.now - s.startedAt);
            const dur = Math.round((s.durationMs ?? 0) / 60000);
            const desc = (s.analysisDescription ?? '').replace(/\s+/g, ' ').slice(0, 140);
            lines.push(`  - ${when} ago, ~${dur}m: **${s.analysisTitle}** — ${desc}`);
        }
    }

    if (lines.length === 1) {
        // Only the header — no real content
        return '';
    }

    let text = lines.join('\n');
    if (text.length > o.maxChars) {
        text = text.slice(0, o.maxChars - 15) + '\n… [truncated]';
    }
    return text;
}

function relativeMinutes(ms: number): string {
    const m = Math.round(ms / 60000);
    if (m < 1) return 'just now';
    if (m < 60) return `${m}m`;
    const h = Math.round(m / 60);
    return `${h}h`;
}

/**
 * Convenience: snapshot + render in one call. Returns null if there's no
 * meaningful data (so callers can cheaply skip injection).
 */
export function getRecentDigest(store: ActivityStore, opts?: DigestOptions): string | null {
    const snap = buildRecentActivitySnapshot(store, opts);
    const rendered = renderDigestMarkdown(snap, opts);
    return rendered || null;
}

// ── Capability hint (cache-friendly, STATIC string) ─────────

/**
 * Static hint telling the assistant that Activity Recorder is enabled and
 * that it can query it on-demand via the `alma activity` CLI through Bash.
 *
 * IMPORTANT: this string MUST stay static — embedding dynamic content here
 * would change every turn and invalidate Anthropic / Gemini prompt caches
 * on the system prompt.
 */
export function renderCapabilityHint(): string {
    return [
        '## Activity Recorder (enabled)',
        '',
        "The user's on-screen activity (screenshots, OCR text, input events, browser URL/tab titles, per-app focus) is being recorded locally. Analyzed sessions also carry extracted structure: PRs, issues, people (@handles), code identifiers, versions, decisions, and a canonical project name.",
        '',
        'Pick the tightest query for the scope the user asked about:',
        '',
        '**Day / multi-day** ("what did I do today / yesterday / 今天干啥了 / recap my week / 打工日记"):',
        '- `alma activity report today` — thematic work journal for today, grouped by project with PR links, @mentions, versions, and decisions. Paste the markdown verbatim; do NOT reformat or time-order it.',
        '- `alma activity report yesterday` — same, for yesterday.',
        '- `alma activity report <YYYY-MM-DD>` — specific date.',
        '- `alma activity report today --force` — bypass the 10-minute cache when a lot has changed.',
        '',
        '**Short-term** ("what was I just doing", last ~2h):',
        '- `alma activity digest [--lookback MIN]` — compact summary of recent sessions + OCR excerpts.',
        '',
        '**Specific lookup** (user references something they saw/read):',
        '- `alma activity sessions [limit]` — list recent sessions (id, time, apps, title).',
        '- `alma activity show <sessionId>` — full session detail incl. OCR text from every snapshot.',
        '- `alma activity search <query>` — keyword search across all OCR text.',
        '- `alma activity search semantic <query>` — embedding-based semantic search.',
        '',
        'Rules:',
        '- For day-scope questions ALWAYS prefer `activity report` over `activity digest` — the digest is time-ordered and shallow, the report is thematic and cites specifics.',
        "- Do NOT speculate about what the user did. If a PR number, person, or version isn't in the tool output, it does not exist.",
        '- Skip these tools entirely when the conversation does not need them — do not fetch activity speculatively.',
    ].join('\n');
}

/**
 * Build a rich on-demand digest that includes OCR excerpts — for use by the
 * `alma activity digest` CLI. This is NOT meant to go into the system prompt
 * (use renderCapabilityHint there); this is returned when the assistant
 * explicitly fetches the digest.
 */
export function renderRichDigest(store: ActivityStore, opts: DigestOptions = {}): string {
    const o = { ...DEFAULTS, ...opts };
    const snap = buildRecentActivitySnapshot(store, opts);
    const lines: string[] = [];
    lines.push('# Recent activity digest');
    lines.push('');

    if (snap.activeSession) {
        const s = snap.activeSession;
        const dur = Math.round((snap.now - s.startedAt) / 60000);
        lines.push(
            `**Active session** (${s.id}) — ${s.appNames.join(', ') || '?'}, started ${dur} min ago, ${s.eventCount} events / ${s.snapshotCount} snapshots.`
        );
        lines.push('');
    }

    if (snap.todayTotalActiveMs > 0) {
        const mins = Math.round(snap.todayTotalActiveMs / 60000);
        const topApps = snap.topApps
            .slice(0, 5)
            .map(a => `${a.app} (${Math.round(a.durationMs / 60000)}m)`)
            .join(', ');
        lines.push(`**Today**: ${mins} min active across ${snap.todaySessionCount} sessions. Top apps: ${topApps}.`);
        lines.push('');
    }

    if (snap.recentAnalyzed.length > 0) {
        lines.push(`**Recent sessions (last ${Math.round(o.lookbackMs / 60000)} min):**`);
        for (const s of snap.recentAnalyzed) {
            const when = new Date(s.startedAt).toISOString().slice(11, 16);
            const dur = Math.round((s.durationMs ?? 0) / 60000);
            lines.push(`- \`${s.id}\` — ${when} (${dur}m) **${s.analysisTitle}**`);
            if (s.analysisDescription) {
                lines.push(`  - ${s.analysisDescription.replace(/\s+/g, ' ')}`);
            }
            const frames = store.listOcrForSession(s.id, 4);
            if (frames.length > 0) {
                const excerpts = frames
                    .map(f => f.text.replace(/\s+/g, ' ').slice(0, 200))
                    .filter(Boolean)
                    .slice(0, 3);
                for (const x of excerpts) lines.push(`  - OCR: ${x}${x.length >= 200 ? '…' : ''}`);
            }
        }
    }

    if (lines.length <= 2) return '_No recent activity recorded._';
    return lines.join('\n');
}

// (Live "what's on screen right now" capture moved to focusedWindowProbe.ts —
// the recorder DB only knows what was OCR'd seconds-to-minutes ago, which is
// the wrong substrate for Hummingbird-style injection. Use probeFocusedWindow
// for live context; this module continues to serve historical recap.)
