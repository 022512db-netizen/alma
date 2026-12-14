/**
 * Pane health detection for abnormal coding-agent states in Herdr panes
 * (Discord: Taichi94; mirrors server-go/internal/herdr/pane_health.go):
 *
 *  1. Usage limit reached — provider/plan quota exhausted (Codex, Claude Code,
 *     pi, omp, etc.) so the pane is NOT reported as "done".
 *  2. Disconnected / exited agent — the agent exited to a bare shell after
 *     printing a reconnect/resume command (Codex "Disconnected from this task.
 *     To reconnect, run: codex resume <id>" above "PS ...>", Claude
 *     "claude --resume <id>", etc.) so the pane is NOT reported as "idle".
 */
import { looksLikeShellPrompt } from './prompt';

export interface UsageLimitInfo {
    message: string;
    reset_text?: string;
    reset_at?: number;
}

export interface DisconnectedInfo {
    agent: string;
    session_id?: string;
    command?: string;
    reason?: string;
}

const ANSI_RE = /\x1b(?:\[[0-?]*[ -/]*[@-~]|\][^\x07\x1b]*(?:\x07|\x1b\\)|[@-Z\\-_])/g;

const USAGE_LIMIT_STRONG =
    /(?:^|[\s■⚠✕✗•·│])(?:you['’]ve hit your (?:(?:weekly|daily|5-hour|session)\s+)?(?:usage\s+)?limit\b|you have hit your (?:(?:weekly|daily|5-hour|session)\s+)?(?:usage\s+)?limit\b|(?:claude\s+|codex\s+)?(?:\d+-hour\s+)?usage limit reached\b|\d+-hour limit reached\b|weekly limit reached\b|usage_limit_reached\b)/i;
const USAGE_LIMIT_ERROR =
    /(?:usage_limit_reached|rate_limit_exceeded|rate_limit_error|usage limit reached|hit your (?:weekly |daily )?(?:usage )?limit|quota exceeded|insufficient_quota|too many requests|429\b.*(?:rate|limit|quota))/i;
const SCREEN_LIMIT_MARK = /^(?:[■⚠✕✗!]\s*|error:\s*)(?:.*(?:rate limit|usage limit|quota exceeded|too many requests).*)/i;

const RESET_IN = /\b(?:try again|resets?)\s+in\s+(?:(\d+)\s*(?:hours?|hrs?|h)\s*)?(?:(\d+)\s*(?:minutes?|mins?|m)\s*)?(?:(\d+)\s*(?:seconds?|secs?|s))?/i;
const RESET_AT =
    /\b(?:try again\s+at|resets?(?:\s+at)?)\s+([A-Za-z]{3,9}\s+\d{1,2}(?:st|nd|rd|th)?(?:,\s*\d{4})?\s+\d{1,2}(?::\d{2})?\s*(?:am|pm)?|\d{1,2}(?::\d{2})?\s*(?:am|pm)|\d{1,2}:\d{2})(?:\s*\(([^)]+)\))?/i;

const WIN_SHELL_PROMPT = /^(?:PS\s+[A-Za-z]:\\[^>]*>|PS\s+[^>]*>|[A-Za-z]:\\[^>]*>)$/;
const CODEX_DISCONNECTED = /disconnected from this task\b[^\n]*/i;
const CODEX_RESUME_CMD = /\b(?:to reconnect,\s*run:|to continue this session,\s*run:?)\s*(codex(?:\.exe)?\s+resume\s+([A-Za-z0-9._-]+))/i;
const CLAUDE_RESUME_CMD = /\b(?:resume this session with:?|to continue,\s*run:?)\s*(claude(?:\.exe)?\s+(?:--resume|-r)\s+([A-Za-z0-9._-]+))/i;
const PI_RESUME_CMD = /\b((?:pi|omp)(?:\.exe)?\s+(?:--session|--resume)\s+([A-Za-z0-9._:/\\-]+))/i;
const DISCONNECTED_HINT = /(?:disconnected from this task|connection (?:closed|lost)|session disconnected|exited unexpectedly|to reconnect,\s*run:)/i;

const LIVE_PROMPT_ROW = /^[>❯›]\s*$/;
const SENT_PROMPT_ROW = /^[>❯›]\s+\S/;

function stripAnsi(s: string): string {
    return s.replace(ANSI_RE, '');
}

function isRule(s: string): boolean {
    return s.length >= 4 && /^[─━═\-_╭╮╰╯┌┐└┘│]+$/.test(s);
}

function formatClock(ms: number): string {
    const d = new Date(ms);
    let h = d.getHours();
    const m = String(d.getMinutes()).padStart(2, '0');
    const ap = h >= 12 ? 'PM' : 'AM';
    h = h % 12 || 12;
    return `${h}:${m} ${ap}`;
}

export function parseResetTime(text: string, nowMs = Date.now()): { resetText?: string; resetAt?: number } {
    const inM = RESET_IN.exec(text);
    if (inM && (inM[1] || inM[2] || inM[3])) {
        const ms =
            (inM[1] ? Number(inM[1]) * 3_600_000 : 0) +
            (inM[2] ? Number(inM[2]) * 60_000 : 0) +
            (inM[3] ? Number(inM[3]) * 1_000 : 0);
        if (ms > 0) {
            const target = nowMs + ms;
            return { resetText: formatClock(target), resetAt: target };
        }
    }
    const atM = RESET_AT.exec(text);
    if (!atM) return {};
    const raw = atM[1].trim();
    const tz = atM[2]?.trim();
    const resetText = tz ? `${raw} (${tz})` : raw;
    const cleaned = raw.replace(/(\d+)(?:st|nd|rd|th)\b/gi, '$1').replace(/\s+/g, ' ');

    // Clock-only: "3:06 PM", "5am", "15:06"
    const clock = /^(\d{1,2})(?::(\d{2}))?\s*(am|pm)?$/i.exec(cleaned);
    if (clock) {
        let h = Number(clock[1]);
        const min = clock[2] ? Number(clock[2]) : 0;
        const ap = clock[3]?.toLowerCase();
        if (ap === 'pm' && h < 12) h += 12;
        if (ap === 'am' && h === 12) h = 0;
        if (h >= 0 && h <= 23 && min >= 0 && min <= 59) {
            const d = new Date(nowMs);
            d.setHours(h, min, 0, 0);
            if (d.getTime() <= nowMs - 120_000) d.setDate(d.getDate() + 1);
            return { resetText, resetAt: d.getTime() };
        }
    }
    const parsed = Date.parse(cleaned);
    if (Number.isFinite(parsed)) return { resetText, resetAt: parsed };
    return { resetText };
}

export function parseUsageLimitText(text: string, nowMs = Date.now(), knownError = false): UsageLimitInfo | null {
    const clean = stripAnsi(text).trim();
    if (!clean) return null;
    if (knownError) {
        if (!USAGE_LIMIT_ERROR.test(clean) && !USAGE_LIMIT_STRONG.test(clean)) return null;
    } else {
        if (!USAGE_LIMIT_STRONG.test(clean)) return null;
    }
    const message = clean.length > 280 ? `${clean.slice(0, 280).trim()}…` : clean;
    const { resetText, resetAt } = parseResetTime(clean, nowMs);
    return {
        message,
        ...(resetText ? { reset_text: resetText } : {}),
        ...(resetAt ? { reset_at: resetAt } : {}),
    };
}

export function parseScreenUsageLimit(screen: string, nowMs = Date.now()): UsageLimitInfo | null {
    if (!screen) return null;
    const lines = stripAnsi(screen)
        .split(/\r?\n/)
        .map(l => l.trim());
    let end = lines.length;
    for (let i = lines.length - 1; i >= Math.max(0, lines.length - 10); i--) {
        if (LIVE_PROMPT_ROW.test(lines[i])) {
            end = i;
            break;
        }
    }
    const tail: string[] = [];
    for (let i = end - 1; i >= 0 && tail.length < 12; i--) {
        const l = lines[i];
        if (!l || isRule(l)) continue;
        if (SENT_PROMPT_ROW.test(l)) break;
        tail.push(l);
    }
    tail.reverse();
    for (let i = tail.length - 1; i >= 0; i--) {
        const line = tail[i];
        const marked = SCREEN_LIMIT_MARK.test(line);
        if (!USAGE_LIMIT_STRONG.test(line) && !marked) continue;
        const parts = [line.replace(/^[■⚠✕✗•·│\s]+/, '')];
        for (let j = i + 1; j < tail.length && j <= i + 2; j++) {
            const next = tail[j];
            if (SENT_PROMPT_ROW.test(next) || next.startsWith('Tip:')) break;
            parts.push(next);
        }
        const info = parseUsageLimitText(parts.join(' ').trim(), nowMs, marked);
        if (info) return info;
    }
    return null;
}

function looksLikeAnyShellPrompt(screen: string): boolean {
    if (looksLikeShellPrompt(screen)) return true;
    const lines = screen.split(/\r?\n/).map(l => l.trim());
    for (let i = lines.length - 1; i >= 0; i--) {
        if (lines[i]) return WIN_SHELL_PROMPT.test(lines[i]);
    }
    return false;
}

export function parseScreenDisconnected(screen: string): DisconnectedInfo | null {
    if (!screen) return null;
    const clean = stripAnsi(screen);
    if (!looksLikeAnyShellPrompt(clean)) return null;
    const raw = clean.split(/\r?\n/);
    const tail: string[] = [];
    let seenPrompt = false;
    for (let i = raw.length - 1; i >= 0 && tail.length < 14; i--) {
        const l = raw[i].trim();
        if (!l) continue;
        if (!seenPrompt) {
            seenPrompt = true;
            continue;
        }
        tail.push(l);
    }
    if (!tail.length) return null;
    tail.reverse();
    const block = tail.join('\n');

    const codexM = CODEX_RESUME_CMD.exec(block);
    if (codexM) {
        const reason = CODEX_DISCONNECTED.exec(block)?.[0].trim() || 'Disconnected from task';
        return { agent: 'codex', session_id: codexM[2], command: codexM[1].trim(), reason };
    }
    const claudeM = CLAUDE_RESUME_CMD.exec(block);
    if (claudeM) {
        const reason = DISCONNECTED_HINT.exec(block)?.[0].trim() || 'Session exited';
        return { agent: 'claude', session_id: claudeM[2], command: claudeM[1].trim(), reason };
    }
    const hintM = DISCONNECTED_HINT.exec(block);
    if (hintM) {
        const piM = PI_RESUME_CMD.exec(block);
        if (piM) {
            const cmd = piM[1].trim();
            const agent = cmd.toLowerCase().startsWith('omp') ? 'omp' : 'pi';
            return { agent, session_id: piM[2], command: cmd, reason: hintM[0].trim() };
        }
    }
    return null;
}

function parseJsonLine(line: string): Record<string, unknown> | null {
    try {
        const v = JSON.parse(line);
        return v && typeof v === 'object' && !Array.isArray(v) ? (v as Record<string, unknown>) : null;
    } catch {
        return null;
    }
}

export function transcriptUsageLimit(agent: string, lines: string[], nowMs = Date.now()): UsageLimitInfo | null {
    if (agent === 'claude') {
        for (let i = lines.length - 1; i >= 0; i--) {
            const j = parseJsonLine(lines[i]);
            if (!j || j.isSidechain === true) continue;
            if (j.type === 'system') continue;
            if (j.type === 'user') {
                if (j.isMeta === true || j.isCompactSummary === true) continue;
                return null;
            }
            if (j.type === 'assistant') {
                const msg = (j.message && typeof j.message === 'object' ? j.message : {}) as Record<string, unknown>;
                const blocks = Array.isArray(msg.content) ? msg.content : [];
                const body = blocks
                    .filter((b): b is { type?: string; text?: string } => !!b && typeof b === 'object')
                    .filter(b => b.type === 'text' && typeof b.text === 'string')
                    .map(b => b.text)
                    .join(' ')
                    .trim();
                const limitFlag =
                    j.isApiErrorMessage === true &&
                    (j.apiError === 'usage_limit_reached' || j.error === 'rate_limit' || j.apiErrorType === 'rate_limit_error' || j.apiErrorStatus === 429);
                const synthetic = msg.model === '<synthetic>';
                if (!limitFlag && !synthetic) return null;
                let info = parseUsageLimitText(body, nowMs, limitFlag);
                if (!info && limitFlag) info = { message: 'Usage limit reached' };
                if (!info) return null;
                const ql = j.quotaLimits as { resetsAt?: number } | undefined;
                const ep = j.apiErrorParams as { rate_limit_info?: { resetsAt?: number } } | undefined;
                const resets = typeof ql?.resetsAt === 'number' ? ql.resetsAt : typeof ep?.rate_limit_info?.resetsAt === 'number' ? ep.rate_limit_info.resetsAt : 0;
                if (resets > 0) {
                    const ms = resets > 1e12 ? Math.round(resets) : Math.round(resets * 1000);
                    info.reset_at = ms;
                    if (!info.reset_text) info.reset_text = formatClock(ms);
                }
                return info;
            }
        }
        return null;
    }
    if (agent === 'codex') {
        let sawDone = false;
        for (let i = lines.length - 1; i >= 0; i--) {
            const j = parseJsonLine(lines[i]);
            if (!j) continue;
            const p = (j.payload && typeof j.payload === 'object' ? j.payload : {}) as Record<string, unknown>;
            const typ = typeof p.type === 'string' ? p.type : '';
            if (j.type === 'event_msg') {
                if (typ === 'error') {
                    return parseUsageLimitText(String(p.message ?? ''), nowMs, true);
                }
                if (typ === 'turn_aborted') {
                    sawDone = true;
                    const info = parseUsageLimitText(`${String(p.message ?? '')} ${String(p.reason ?? '')}`, nowMs, true);
                    if (info) return info;
                } else if (typ === 'task_complete') {
                    sawDone = true;
                } else if (typ === 'task_started' || typ === 'agent_message') {
                    return null;
                } else if (typ === 'token_count' && sawDone) {
                    const rl = p.rate_limits as Record<string, { used_percent?: number; resets_at?: number }> | undefined;
                    for (const slot of ['primary', 'secondary'] as const) {
                        const b = rl?.[slot];
                        if (b && typeof b.used_percent === 'number' && b.used_percent >= 100) {
                            const info: UsageLimitInfo = { message: "You've hit your usage limit." };
                            if (typeof b.resets_at === 'number' && b.resets_at > 0) {
                                const ms = b.resets_at > 1e12 ? Math.round(b.resets_at) : Math.round(b.resets_at * 1000);
                                info.reset_at = ms;
                                info.reset_text = formatClock(ms);
                            }
                            return info;
                        }
                    }
                }
            } else if (j.type === 'response_item' && typ === 'message' && p.role === 'assistant') {
                return null;
            }
        }
        return null;
    }
    if (agent === 'pi' || agent === 'omp') {
        for (let i = lines.length - 1; i >= 0; i--) {
            const j = parseJsonLine(lines[i]);
            if (!j || j.type !== 'message') continue;
            const m = (j.message && typeof j.message === 'object' ? j.message : {}) as Record<string, unknown>;
            if (m.role === 'user' || m.role === 'toolResult') return null;
            if (m.role === 'assistant') {
                if (m.stopReason !== 'error') return null;
                let errMsg = typeof m.errorMessage === 'string' ? m.errorMessage : '';
                if (!errMsg && Array.isArray(m.content)) {
                    errMsg = m.content
                        .filter((b): b is { type?: string; text?: string } => !!b && typeof b === 'object')
                        .filter(b => b.type === 'text' && typeof b.text === 'string')
                        .map(b => b.text)
                        .join(' ');
                }
                return parseUsageLimitText(errMsg, nowMs, true);
            }
        }
    }
    return null;
}

export function sameUsageLimit(a: UsageLimitInfo | null | undefined, b: UsageLimitInfo | null | undefined): boolean {
    if (!a && !b) return true;
    if (!a || !b) return false;
    return a.message === b.message && (a.reset_text ?? '') === (b.reset_text ?? '') && (a.reset_at ?? 0) === (b.reset_at ?? 0);
}

export function sameDisconnected(a: DisconnectedInfo | null | undefined, b: DisconnectedInfo | null | undefined): boolean {
    if (!a && !b) return true;
    if (!a || !b) return false;
    return a.agent === b.agent && (a.session_id ?? '') === (b.session_id ?? '') && (a.command ?? '') === (b.command ?? '') && (a.reason ?? '') === (b.reason ?? '');
}
