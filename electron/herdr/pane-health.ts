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
import { claudeComposer, codexComposer, piComposer, pickerOpen, waitsOnPerson } from './core-status';
import { inputBoxShows } from '../../shared/lib/herdr/prompt';
import { looksLikeShellPrompt, permissionPrompt } from './prompt';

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

// eslint-disable-next-line no-control-regex
const ANSI_RE = /\x1b(?:\[[0-?]*[ -/]*[@-~]|\][^\x07\x1b]*(?:\x07|\x1b\\)|[@-Z\\-_])/g;

const USAGE_LIMIT_STRONG =
    /(?:^|[\s■⚠✕✗•·│:])(?:you['’]ve hit your (?:(?:weekly|daily|\d+-hour|session)\s+)?(?:usage\s+)?limit\b|you have hit your (?:(?:weekly|daily|\d+-hour|session)\s+)?(?:usage\s+)?limit\b|(?:claude\s+|codex\s+)?(?:\d+-hour\s+)?usage limit reached\b|\d+-hour limit reached\b|weekly limit reached\b|usage_limit_reached\b)/i;
const USAGE_LIMIT_ERROR =
    /(?:usage_limit_reached|rate_limit_exceeded|rate_limit_error|usage limit reached|hit your (?:(?:weekly|daily|\d+-hour|session)\s+)?(?:usage\s+)?limit|quota exceeded|insufficient_quota|too many requests|429\b.*(?:rate|limit|quota|rejected|too many))/i;
const SCREEN_LIMIT_MARK =
    /^(?:[■⚠✕✗!]\s*|(?:api\s+)?error:\s*)(?:.*(?:rate limit|usage limit|quota exceeded|too many requests|429\b|hit your (?:(?:weekly|daily|\d+-hour|session)\s+)?(?:usage\s+)?limit).*)/i;
const BILLING_QUOTA =
    /(?:insufficient[_\s]quota|out of credits|credit balance is too low|insufficient (?:balance|credits?)|billing hard limit|check your (?:plan and )?billing)/i;

const RETRY_AFTER_HTTP = /\bretry[-_\s]?after\s*[:=]\s*([A-Z][a-z]{2},\s+\d{1,2}\s+[A-Z][a-z]{2}\s+\d{4}\s+\d{2}:\d{2}:\d{2}\s+GMT)/i;
const RETRY_AFTER_DUR = /\bretry[-_\s]?after\s*[:=]\s*(\d+(?:\.\d+)?)\s*(ms|s|sec|secs|seconds?|m|min|mins|minutes?|h|hr|hrs|hours?)?\b/i;
const JSON_RESETS_AT = /"resets_?at"\s*:\s*(\d{9,13})\b/i;
const JSON_RESETS_AT_ISO = /"resets_?at"\s*:\s*"([^"]+)"/i;
const JSON_RESETS_IN_SEC = /"(?:resets_in_seconds|retry_after_seconds)"\s*:\s*(\d+(?:\.\d+)?)\b/i;
const RESET_IN =
    /\b(?:try again|resets?)\s+in\s+(?:(\d+)\s*(?:hours?|hrs?|h)(?:\s*(?:,|and)\s*|\s+)?)?(?:(\d+)\s*(?:minutes?|mins?|m)(?:\s*(?:,|and)\s*|\s+)?)?(?:(\d+)\s*(?:seconds?|secs?|s))?/i;
const RESET_AT =
    /\b(?:try again\s+(?:at|before|after)|resets?(?:\s+at)?)\s+(\d{4}-\d{2}-\d{2}[T ]\d{1,2}:\d{2}(?::\d{2})?|[A-Za-z]{3,9}\s+\d{1,2}(?:st|nd|rd|th)?(?:,\s*\d{4})?,?\s+\d{1,2}(?::\d{2})?\s*(?:am|pm)?|\d{1,2}(?::\d{2})?\s*(?:am|pm)|\d{1,2}:\d{2})(?:\s*(?:\(([^)]+)\)|((?:UTC|GMT)(?:[+-]\d{1,2}(?::?\d{2})?)?|Z)\b))?/i;
const FIXED_ZONE = /^(?:UTC|GMT)(?:\s*([+-])\s*(\d{1,2})(?::?(\d{2}))?)?$/i;
const MODEL_SWITCH_ROW = /^(?:(?:default\s+|session-only\s+)?model:\s+\S|model\s+changed\s+to\b|set\s+model\s+to\b)/i;
const WIN_SHELL_PROMPT = /^(?:PS\s+[A-Za-z]:\\[^>]*>|PS\s+[^>]*>|[A-Za-z]:\\[^>]*>)$/;
const STRICT_SHELL_END = /[%$#>❯➜λ»→]$/u;
const STRICT_SHELL_HEAD = /^[➜❯λ]\s/u;
const AGENT_FOOTER_NOTICE =
    /(?:\?\s*for shortcuts|shift\+tab\s+to\s+cycle|\besc(?:ape)?\s+to\s+cancel\b|\benter\s+to\s+(?:confirm|select|submit)\b|\bpress enter to confirm\b)/i;
const CODEX_BANNER = /(?:openai codex\b|\b(?:started new|new) session\b)/i;
const CODEX_FULL_CONTEXT = /\b100%\s+(?:context\s+)?left\b/i;
const CODEX_TURN_ROW = /^(?:[•●⏺]\s|›\s+\S|Worked for\b)/;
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

const SHORT_MONTHS = ['Jan', 'Feb', 'Mar', 'Apr', 'May', 'Jun', 'Jul', 'Aug', 'Sep', 'Oct', 'Nov', 'Dec'];

function formatClock(ms: number): string {
    const d = new Date(ms);
    let h = d.getHours();
    const m = String(d.getMinutes()).padStart(2, '0');
    const ap = h >= 12 ? 'PM' : 'AM';
    h = h % 12 || 12;
    return `${h}:${m} ${ap}`;
}

function formatResetTarget(targetMs: number, nowMs: number): string {
    const t = new Date(targetMs);
    const n = new Date(nowMs);
    if (t.getFullYear() === n.getFullYear() && t.getMonth() === n.getMonth() && t.getDate() === n.getDate()) {
        return formatClock(targetMs);
    }
    return `${SHORT_MONTHS[t.getMonth()]} ${t.getDate()} ${formatClock(targetMs)}`;
}

const MONTHS: Record<string, number> = {
    jan: 1,
    january: 1,
    feb: 2,
    february: 2,
    mar: 3,
    march: 3,
    apr: 4,
    april: 4,
    may: 5,
    jun: 6,
    june: 6,
    jul: 7,
    july: 7,
    aug: 8,
    august: 8,
    sep: 9,
    sept: 9,
    september: 9,
    oct: 10,
    october: 10,
    nov: 11,
    november: 11,
    dec: 12,
    december: 12,
};

function parseFixedOffsetMinutes(tz: string): number | null {
    const trimmed = tz.trim();
    if (!trimmed) return null;
    if (/^z$/i.test(trimmed)) return 0;
    const m = FIXED_ZONE.exec(trimmed);
    if (!m) return null;
    if (!m[1]) return 0;
    const h = Number(m[2]);
    const min = m[3] ? Number(m[3]) : 0;
    const total = h * 60 + min;
    return m[1] === '-' ? -total : total;
}

function tzWallParts(epochMs: number, tz: string): { year: number; month: number; day: number; hour: number; minute: number; second: number } | null {
    const fixed = parseFixedOffsetMinutes(tz);
    if (fixed !== null) {
        const d = new Date(epochMs + fixed * 60_000);
        return {
            year: d.getUTCFullYear(),
            month: d.getUTCMonth() + 1,
            day: d.getUTCDate(),
            hour: d.getUTCHours(),
            minute: d.getUTCMinutes(),
            second: d.getUTCSeconds(),
        };
    }
    try {
        const parts = new Intl.DateTimeFormat('en-US', {
            timeZone: tz,
            year: 'numeric',
            month: '2-digit',
            day: '2-digit',
            hour: '2-digit',
            minute: '2-digit',
            second: '2-digit',
            hourCycle: 'h23',
        }).formatToParts(new Date(epochMs));
        const get = (t: string) => Number(parts.find(p => p.type === t)?.value ?? NaN);
        const year = get('year');
        const month = get('month');
        const day = get('day');
        const hour = get('hour');
        const minute = get('minute');
        const second = get('second');
        if ([year, month, day, hour, minute, second].some(n => !Number.isFinite(n))) return null;
        return { year, month, day, hour, minute, second };
    } catch {
        return null;
    }
}

function zonedWallToEpochMs(year: number, month: number, day: number, hour: number, minute: number, second: number, tz: string | undefined): number | null {
    if (!tz) {
        return new Date(year, month - 1, day, hour, minute, second, 0).getTime();
    }
    const fixed = parseFixedOffsetMinutes(tz);
    if (fixed !== null) {
        return Date.UTC(year, month - 1, day, hour, minute, second, 0) - fixed * 60_000;
    }
    let guess = Date.UTC(year, month - 1, day, hour, minute, second, 0);
    const want = guess;
    for (let i = 0; i < 2; i++) {
        const p = tzWallParts(guess, tz);
        if (!p) return null;
        const got = Date.UTC(p.year, p.month - 1, p.day, p.hour, p.minute, p.second, 0);
        const diff = want - got;
        if (diff === 0) break;
        guess += diff;
    }
    return guess;
}

export function parseResetTime(text: string, nowMs = Date.now()): { resetText?: string; resetAt?: number } {
    const jsonAt = JSON_RESETS_AT.exec(text);
    if (jsonAt) {
        const raw = Number(jsonAt[1]);
        if (Number.isFinite(raw) && raw > 0) {
            const ms = raw >= 1e12 ? Math.round(raw) : Math.round(raw * 1000);
            if (ms > nowMs - 2 * 60_000) {
                return { resetText: formatResetTarget(ms, nowMs), resetAt: ms };
            }
        }
    }
    const jsonIso = JSON_RESETS_AT_ISO.exec(text);
    if (jsonIso) {
        const ms = Date.parse(jsonIso[1].trim());
        if (Number.isFinite(ms) && ms > nowMs - 2 * 60_000) {
            return { resetText: formatResetTarget(ms, nowMs), resetAt: ms };
        }
    }
    const jsonIn = JSON_RESETS_IN_SEC.exec(text);
    if (jsonIn) {
        const sec = Number(jsonIn[1]);
        if (Number.isFinite(sec) && sec > 0) {
            const target = nowMs + Math.round(sec * 1000);
            return { resetText: formatResetTarget(target, nowMs), resetAt: target };
        }
    }
    const httpM = RETRY_AFTER_HTTP.exec(text);
    if (httpM) {
        const ms = Date.parse(httpM[1].trim());
        if (Number.isFinite(ms)) {
            return { resetText: formatClock(ms), resetAt: ms };
        }
    }
    const durM = RETRY_AFTER_DUR.exec(text);
    if (durM) {
        const n = Number(durM[1]);
        if (Number.isFinite(n) && n > 0) {
            const unit = (durM[2] ?? '').toLowerCase();
            let ms = Math.round(n * 1_000);
            if (unit === 'ms') ms = Math.round(n);
            else if (unit.startsWith('h')) ms = Math.round(n * 3_600_000);
            else if (unit.startsWith('m')) ms = Math.round(n * 60_000);
            if (ms > 0) {
                const target = nowMs + ms;
                return { resetText: formatClock(target), resetAt: target };
            }
        }
    }
    const inM = RESET_IN.exec(text);
    if (inM && (inM[1] || inM[2] || inM[3])) {
        const ms = (inM[1] ? Number(inM[1]) * 3_600_000 : 0) + (inM[2] ? Number(inM[2]) * 60_000 : 0) + (inM[3] ? Number(inM[3]) * 1_000 : 0);
        if (ms > 0) {
            const target = nowMs + ms;
            return { resetText: formatClock(target), resetAt: target };
        }
    }
    const atM = RESET_AT.exec(text);
    if (!atM) return {};
    const raw = atM[1].trim();
    const tz = (atM[2] ?? atM[3])?.trim();
    const resetText = tz ? `${raw} (${tz})` : raw;
    const cleaned = raw.replace(/(\d+)(?:st|nd|rd|th)\b/gi, '$1').replace(/\s+/g, ' ');
    const validTz = tz && tzWallParts(nowMs, tz) ? tz : undefined;
    const ref = validTz
        ? tzWallParts(nowMs, validTz)!
        : (() => {
              const d = new Date(nowMs);
              return { year: d.getFullYear(), month: d.getMonth() + 1, day: d.getDate(), hour: d.getHours(), minute: d.getMinutes(), second: d.getSeconds() };
          })();

    // ISO-like date+time: "2026-12-16 11:30", "2026-12-16T11:30:00"
    const iso = /^(\d{4})-(\d{2})-(\d{2})[T ](\d{1,2}):(\d{2})(?::(\d{2}))?$/.exec(cleaned);
    if (iso) {
        const ms = zonedWallToEpochMs(Number(iso[1]), Number(iso[2]), Number(iso[3]), Number(iso[4]), Number(iso[5]), Number(iso[6] ?? 0), validTz);
        if (ms !== null && Number.isFinite(ms)) return { resetText, resetAt: ms };
    }

    // Month Day [, Year] [,] H[:MM] [AM|PM]
    const md = /^([A-Za-z]{3,9})\s+(\d{1,2})(?:,\s*(\d{4}))?,?\s+(\d{1,2})(?::(\d{2}))?\s*(am|pm)?$/i.exec(cleaned);
    if (md) {
        const month = MONTHS[md[1].toLowerCase()];
        const day = Number(md[2]);
        const hasYear = Boolean(md[3]);
        const year = hasYear ? Number(md[3]) : ref.year;
        let h = Number(md[4]);
        const min = md[5] ? Number(md[5]) : 0;
        const ap = md[6]?.toLowerCase();
        if (ap === 'pm' && h < 12) h += 12;
        if (ap === 'am' && h === 12) h = 0;
        if (month && day >= 1 && day <= 31 && h >= 0 && h <= 23 && min >= 0 && min <= 59) {
            let cand = zonedWallToEpochMs(year, month, day, h, min, 0, validTz);
            if (cand !== null && !hasYear && cand < nowMs - 120_000) {
                cand = zonedWallToEpochMs(year + 1, month, day, h, min, 0, validTz);
            }
            if (cand !== null && Number.isFinite(cand)) return { resetText, resetAt: cand };
        }
    }

    // Clock-only: "3:06 PM", "11:30am", "5am", "15:06"
    const clock = /^(\d{1,2})(?::(\d{2}))?\s*(am|pm)?$/i.exec(cleaned);
    if (clock) {
        let h = Number(clock[1]);
        const min = clock[2] ? Number(clock[2]) : 0;
        const ap = clock[3]?.toLowerCase();
        if (ap === 'pm' && h < 12) h += 12;
        if (ap === 'am' && h === 12) h = 0;
        if (h >= 0 && h <= 23 && min >= 0 && min <= 59) {
            let cand = zonedWallToEpochMs(ref.year, ref.month, ref.day, h, min, 0, validTz);
            if (cand !== null && cand <= nowMs - 120_000) {
                const nextDay = new Date(Date.UTC(ref.year, ref.month - 1, ref.day + 1));
                cand = zonedWallToEpochMs(nextDay.getUTCFullYear(), nextDay.getUTCMonth() + 1, nextDay.getUTCDate(), h, min, 0, validTz);
            }
            if (cand !== null && Number.isFinite(cand)) return { resetText, resetAt: cand };
        }
    }
    const parsed = Date.parse(cleaned);
    if (Number.isFinite(parsed)) return { resetText, resetAt: parsed };
    return { resetText };
}

export function isBillingQuotaWithoutReset(u: UsageLimitInfo | null | undefined): boolean {
    return !!u && !(u.reset_at && u.reset_at > 0) && BILLING_QUOTA.test(u.message);
}

export function usageLimitIncidentKey(u: UsageLimitInfo | null | undefined): string {
    if (!u) return '';
    if (u.reset_at && u.reset_at > 0) return `at:${Math.floor(u.reset_at / 60_000)}`;
    if (u.reset_text) return `txt:${u.reset_text.trim().toLowerCase()}`;
    return `msg:${u.message.trim().toLowerCase()}`;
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
        if (SENT_PROMPT_ROW.test(l) || MODEL_SWITCH_ROW.test(l)) break;
        tail.push(l);
    }
    tail.reverse();
    for (let i = tail.length - 1; i >= 0; i--) {
        const line = tail[i];
        const marked = SCREEN_LIMIT_MARK.test(line);
        if (!USAGE_LIMIT_STRONG.test(line) && !marked) continue;
        const parts = [line.replace(/^[■⚠✕✗•·│\s]+/, '')];
        for (let j = i + 1; j < tail.length && j <= i + 3; j++) {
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

/**
 * Whether `screen` ends at a bare shell prompt (such as `>`, `❯`, `PS C:\...>`,
 * `user@host ~ %`) with no agent composer, footer, picker, or permission/question
 * dialog on screen. Used to clear stale "blocked" status when a Herdr agent
 * exited/disconnected back to a shell without a reconnect banner (Discord: jym).
 */
export function isBareShellScreen(screen: string): boolean {
    if (!screen) return false;
    const clean = stripAnsi(screen);
    const rawLines = clean.split(/\r?\n/);
    let last = '';
    for (let i = rawLines.length - 1; i >= 0; i--) {
        const t = rawLines[i].trim();
        if (t) {
            last = t;
            break;
        }
    }
    if (!last) return false;
    if (!WIN_SHELL_PROMPT.test(last)) {
        if (!STRICT_SHELL_END.test(last) && !STRICT_SHELL_HEAD.test(last)) return false;
        // Reject XML/HTML closing tags like "</tag>" that end with ">".
        if (last.endsWith('>') && last.includes('<')) return false;
    }
    if (waitsOnPerson(clean) || pickerOpen(clean) || inputBoxShows(clean) || permissionPrompt(clean) !== null) return false;
    if (claudeComposer(clean) !== null || codexComposer(clean) !== null || piComposer(clean) !== null) return false;
    for (let i = rawLines.length - 1, seen = 0; i >= 0 && seen < 6; i--) {
        const t = rawLines[i].trim();
        if (!t) continue;
        seen++;
        if (AGENT_FOOTER_NOTICE.test(t)) return false;
    }
    return true;
}

/**
 * Whether a Codex TUI screen shows a freshly started empty session (after `/new`
 * or `/clear`) with no conversation turns above its composer (Discord: xy).
 */
export function codexScreenShowsNewSession(screen: string): boolean {
    if (!screen) return false;
    const clean = stripAnsi(screen);
    if (waitsOnPerson(clean) || pickerOpen(clean)) return false;
    const rows = clean.split(/\r?\n/).map(l => l.replace(/\s+$/, ''));
    let composerIdx = -1;
    for (let i = rows.length - 1; i >= 0; i--) {
        if (!/^›(?:\s|$)/.test(rows[i])) continue;
        let end = i + 1;
        while (end < rows.length && rows[end] !== '') end++;
        if (!rows.slice(end).some(l => l !== '' && !/^\s/.test(l))) {
            composerIdx = i;
            break;
        }
    }
    if (composerIdx < 0) return false;
    let hasBanner = false;
    for (let i = 0; i < composerIdx; i++) {
        const trimmed = rows[i].trim();
        if (!trimmed) continue;
        if (CODEX_TURN_ROW.test(trimmed)) return false;
        if (CODEX_BANNER.test(trimmed)) hasBanner = true;
    }
    if (hasBanner) return true;
    for (let i = composerIdx + 1; i < rows.length; i++) {
        if (CODEX_FULL_CONTEXT.test(rows[i])) return true;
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

function parseCreditBalance(raw: unknown): number | null {
    if (typeof raw === 'number') return Number.isFinite(raw) ? raw : null;
    if (typeof raw === 'string') {
        const cleaned = raw.trim().replace(/^\$/, '').replace(/,/g, '');
        if (!cleaned) return null;
        const n = Number(cleaned);
        return Number.isFinite(n) ? n : null;
    }
    return null;
}

/**
 * Whether a Codex `rate_limits` snapshot shows usable credits (unlimited or
 * positive balance), meaning primary/secondary subscription windows at 100% do
 * not block requests (Discord: wawaa).
 */
function codexHasAvailableCredits(rl: Record<string, unknown> | undefined): boolean {
    if (!rl) return false;
    const credits = rl.credits && typeof rl.credits === 'object' ? (rl.credits as Record<string, unknown>) : null;
    if (!credits) return false;
    if (credits.unlimited === true) return true;
    if (credits.has_credits !== true) return false;
    const bal = parseCreditBalance(credits.balance);
    return bal === null || bal > 0;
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
                const resets =
                    typeof ql?.resetsAt === 'number' ? ql.resetsAt : typeof ep?.rate_limit_info?.resetsAt === 'number' ? ep.rate_limit_info.resetsAt : 0;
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
        let sawAborted = false;
        let sawComplete = false;
        let sawAssistant = false;
        let pendingTokenLimit: UsageLimitInfo | null = null;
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
                    const reason = String(p.reason ?? '');
                    const info = parseUsageLimitText(`${String(p.message ?? '')} ${reason}`, nowMs, true);
                    if (info) return info;
                    if (reason.trim().toLowerCase() === 'interrupted') return null;
                    sawAborted = true;
                } else if (typ === 'task_complete') {
                    sawComplete = true;
                    if (typeof p.last_agent_message === 'string' && p.last_agent_message.trim() !== '') {
                        sawAssistant = true;
                    }
                } else if (typ === 'task_started' || typ === 'user_message') {
                    return sawAssistant ? null : pendingTokenLimit;
                } else if (typ === 'agent_message') {
                    sawAssistant = true;
                    if (!sawAborted) return null;
                } else if (typ === 'item_completed') {
                    const item = p.item && typeof p.item === 'object' ? (p.item as Record<string, unknown>) : null;
                    if (item?.type === 'AgentMessage') {
                        sawAssistant = true;
                        if (!sawAborted) return null;
                    }
                } else if (typ === 'token_count' && (sawAborted || sawComplete)) {
                    const rl = p.rate_limits && typeof p.rate_limits === 'object' ? (p.rate_limits as Record<string, unknown>) : undefined;
                    if (!rl) continue;
                    const reachedType = typeof rl.rate_limit_reached_type === 'string' ? rl.rate_limit_reached_type.trim() : '';
                    const explicitReached = reachedType !== '' || rl.spend_control_reached === true;
                    if (!explicitReached && codexHasAvailableCredits(rl)) continue;
                    for (const slot of ['primary', 'secondary'] as const) {
                        const b = rl[slot] && typeof rl[slot] === 'object' ? (rl[slot] as { used_percent?: number; resets_at?: number }) : undefined;
                        if (b && typeof b.used_percent === 'number' && b.used_percent >= 100) {
                            const info: UsageLimitInfo = { message: "You've hit your usage limit." };
                            if (typeof b.resets_at === 'number' && b.resets_at > 0) {
                                const ms = b.resets_at > 1e12 ? Math.round(b.resets_at) : Math.round(b.resets_at * 1000);
                                info.reset_at = ms;
                                info.reset_text = formatClock(ms);
                            }
                            if (explicitReached || sawAborted) return info;
                            if (!pendingTokenLimit && !sawAssistant) pendingTokenLimit = info;
                            break;
                        }
                    }
                }
            } else if (j.type === 'response_item' && typ === 'message' && p.role === 'assistant') {
                sawAssistant = true;
                if (!sawAborted) return null;
            }
        }
        return sawAssistant ? null : pendingTokenLimit;
    }
    if (agent === 'pi' || agent === 'omp') {
        for (let i = lines.length - 1; i >= 0; i--) {
            const j = parseJsonLine(lines[i]);
            if (!j) continue;
            if (j.type === 'model_change') return null;
            if (j.type !== 'message') continue;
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
    return (
        a.agent === b.agent && (a.session_id ?? '') === (b.session_id ?? '') && (a.command ?? '') === (b.command ?? '') && (a.reason ?? '') === (b.reason ?? '')
    );
}
