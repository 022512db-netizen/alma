/**
 * Activity Summary Generator
 *
 * Aggregates activity_sessions + activity_events into daily / weekly stats
 * and (optionally) produces a natural-language narrative via the tool model.
 */

import { generateText } from 'ai';
import { getEffectiveToolModel } from '../tool-model';
import { parseModelString } from '../model-utils';
import { getAIModelByProviderId } from '../ai-model';
import type { ActivityStore, ActivitySummaryRow } from './activityStore';

export interface DailyStats {
    dateKey: string;
    sessionCount: number;
    totalActiveMs: number;
    analyzedCount: number;
    notWorthCount: number;
    snapshotCount: number;
    ocrCharCount: number;
    apps: Array<{ app: string; durationMs: number }>;
    hours: Array<{ hour: number; count: number }>;
    keyMoments: Array<{ sessionId: string; title: string; startedAt: number; durationMs: number }>;
}

export interface WeeklyStats {
    weekKey: string;
    startDate: string;
    endDate: string;
    totalActiveMs: number;
    sessionCount: number;
    apps: Array<{ app: string; durationMs: number }>;
    daily: Array<{ dateKey: string; activeMs: number; sessionCount: number }>;
}

function pad2(n: number): string {
    return String(n).padStart(2, '0');
}

function yyyyMmDd(d: Date): string {
    return `${d.getFullYear()}-${pad2(d.getMonth() + 1)}-${pad2(d.getDate())}`;
}

function parseDateKey(s: string): Date {
    const [y, m, d] = s.split('-').map(Number);
    return new Date(y, (m ?? 1) - 1, d ?? 1);
}

function dayRange(dateKey: string): { start: number; end: number } {
    const start = parseDateKey(dateKey);
    start.setHours(0, 0, 0, 0);
    const end = new Date(start);
    end.setDate(end.getDate() + 1);
    return { start: start.getTime(), end: end.getTime() };
}

function weekKeyOf(d: Date): string {
    // ISO 8601 week — quick approximation
    const date = new Date(Date.UTC(d.getFullYear(), d.getMonth(), d.getDate()));
    const dayNum = (date.getUTCDay() + 6) % 7;
    date.setUTCDate(date.getUTCDate() - dayNum + 3);
    const firstThursday = new Date(Date.UTC(date.getUTCFullYear(), 0, 4));
    const diff = (date.getTime() - firstThursday.getTime()) / 86400000;
    const week = 1 + Math.round((diff - ((firstThursday.getUTCDay() + 6) % 7)) / 7);
    return `${date.getUTCFullYear()}-W${pad2(week)}`;
}

// ── Aggregation ──────────────────────────────────────────────

function aggregateDaily(store: ActivityStore, dateKey: string): DailyStats {
    const { start, end } = dayRange(dateKey);
    const sessions = store.listSessions({ since: start, until: end, limit: 1000 });

    let totalActiveMs = 0;
    let analyzedCount = 0;
    let notWorthCount = 0;
    let snapshotCount = 0;
    const appDur = new Map<string, number>();
    const hourBuckets = new Array(24).fill(0) as number[];
    const keyMoments: DailyStats['keyMoments'] = [];
    let ocrCharCount = 0;

    for (const s of sessions) {
        const duration = s.durationMs ?? (s.endedAt ? s.endedAt - s.startedAt : 0);
        totalActiveMs += Math.max(0, duration);
        snapshotCount += s.snapshotCount;
        if (s.analysisStatus === 'analyzed') analyzedCount++;
        if (s.analysisStatus === 'not_worth') notWorthCount++;

        // Apps — use accurate per-app focus durations when available
        const perApp = store.perAppDurationsForSession(s.id);
        if (perApp.size > 0) {
            for (const [app, ms] of perApp) {
                appDur.set(app, (appDur.get(app) ?? 0) + ms);
            }
        }
        // Hour of day
        const h = new Date(s.startedAt).getHours();
        if (h >= 0 && h < 24) hourBuckets[h]++;
        // Key moments: longest / most-eventful sessions that were analyzed
        if (s.analysisStatus === 'analyzed' && s.analysisTitle) {
            keyMoments.push({
                sessionId: s.id,
                title: s.analysisTitle,
                startedAt: s.startedAt,
                durationMs: duration,
            });
        }

        // OCR chars — sum approximate
        const ocr = store.listOcrForSession(s.id, 500);
        for (const f of ocr) ocrCharCount += f.charCount;
    }

    keyMoments.sort((a, b) => b.durationMs - a.durationMs);
    const apps = [...appDur.entries()]
        .map(([app, durationMs]) => ({ app, durationMs: Math.round(durationMs) }))
        .sort((a, b) => b.durationMs - a.durationMs)
        .slice(0, 10);
    const hours = hourBuckets.map((count, hour) => ({ hour, count }));

    return {
        dateKey,
        sessionCount: sessions.length,
        totalActiveMs,
        analyzedCount,
        notWorthCount,
        snapshotCount,
        ocrCharCount,
        apps,
        hours,
        keyMoments: keyMoments.slice(0, 10),
    };
}

function aggregateWeekly(store: ActivityStore, endDate: Date): WeeklyStats {
    // Take last 7 days ending on endDate
    const daily: WeeklyStats['daily'] = [];
    const appDur = new Map<string, number>();
    let totalActiveMs = 0;
    let sessionCount = 0;
    const startDate = new Date(endDate);
    startDate.setDate(endDate.getDate() - 6);

    for (let i = 0; i < 7; i++) {
        const d = new Date(startDate);
        d.setDate(startDate.getDate() + i);
        const key = yyyyMmDd(d);
        const stats = aggregateDaily(store, key);
        daily.push({ dateKey: key, activeMs: stats.totalActiveMs, sessionCount: stats.sessionCount });
        totalActiveMs += stats.totalActiveMs;
        sessionCount += stats.sessionCount;
        for (const { app, durationMs } of stats.apps) {
            appDur.set(app, (appDur.get(app) ?? 0) + durationMs);
        }
    }
    const apps = [...appDur.entries()]
        .map(([app, durationMs]) => ({ app, durationMs: Math.round(durationMs) }))
        .sort((a, b) => b.durationMs - a.durationMs)
        .slice(0, 10);

    return {
        weekKey: weekKeyOf(endDate),
        startDate: yyyyMmDd(startDate),
        endDate: yyyyMmDd(endDate),
        totalActiveMs,
        sessionCount,
        apps,
        daily,
    };
}

// ── Narrative generation ────────────────────────────────────

async function generateNarrative(stats: DailyStats | WeeklyStats, kind: 'daily' | 'weekly'): Promise<{ text: string | null; model: string | null }> {
    const tool = await getEffectiveToolModel();
    if (!tool.model) return { text: null, model: null };
    const parsed = parseModelString(tool.model);
    if (!parsed) return { text: null, model: null };
    const ai = await getAIModelByProviderId(parsed.providerId, parsed.modelId);
    if (!ai) return { text: null, model: null };

    const system = `You write short narrative summaries of the user's computing activity. 3-6 sentences. Neutral, factual, avoid speculation or value judgements. Write in the same language the apps/OCR text are in (default English).`;

    const body = kind === 'daily' ? describeDaily(stats as DailyStats) : describeWeekly(stats as WeeklyStats);

    try {
        const r = await generateText({ model: ai, system, prompt: body, maxRetries: 1 });
        return { text: r.text.trim(), model: tool.model };
    } catch (err) {
        console.error('[ActivitySummary] narrative generation failed:', err);
        return { text: null, model: tool.model };
    }
}

function describeDaily(s: DailyStats): string {
    const mins = Math.round(s.totalActiveMs / 60000);
    const topApps =
        s.apps
            .slice(0, 5)
            .map(a => `${a.app} (${Math.round(a.durationMs / 60000)}m)`)
            .join(', ') || '(none)';
    const moments =
        s.keyMoments
            .slice(0, 5)
            .map(m => `• ${m.title}`)
            .join('\n') || '(none)';
    return `Date: ${s.dateKey}
Active time: ${mins} minutes across ${s.sessionCount} sessions
Analyzed: ${s.analyzedCount}   Not worth: ${s.notWorthCount}
Top apps: ${topApps}

Notable sessions:
${moments}`;
}

function describeWeekly(s: WeeklyStats): string {
    const totalMin = Math.round(s.totalActiveMs / 60000);
    const daily = s.daily.map(d => `${d.dateKey}: ${Math.round(d.activeMs / 60000)}m (${d.sessionCount} sessions)`).join('\n');
    const topApps =
        s.apps
            .slice(0, 5)
            .map(a => `${a.app} (${Math.round(a.durationMs / 60000)}m)`)
            .join(', ') || '(none)';
    return `Week ${s.weekKey} (${s.startDate} … ${s.endDate})
Total active time: ${totalMin} minutes across ${s.sessionCount} sessions
Top apps: ${topApps}

Daily breakdown:
${daily}`;
}

// ── Public API ──────────────────────────────────────────────

export async function generateDailySummary(store: ActivityStore, dateKey: string, opts: { withNarrative?: boolean } = {}): Promise<ActivitySummaryRow> {
    const stats = aggregateDaily(store, dateKey);

    // Consider the summary "partial" if the date is today (still in progress).
    const today = yyyyMmDd(new Date());
    const isPartial = dateKey >= today;

    let narrative: string | null = null;
    let model: string | null = null;
    if (opts.withNarrative) {
        const r = await generateNarrative(stats, 'daily');
        narrative = r.text;
        model = r.model;
    }

    return store.upsertSummary({
        kind: 'daily',
        dateKey,
        summary: narrative,
        stats: stats as unknown as Record<string, unknown>,
        model,
        isPartial,
    });
}

export async function generateWeeklySummary(store: ActivityStore, endDateKey: string, opts: { withNarrative?: boolean } = {}): Promise<ActivitySummaryRow> {
    const end = parseDateKey(endDateKey);
    const stats = aggregateWeekly(store, end);

    const today = yyyyMmDd(new Date());
    const isPartial = endDateKey >= today;

    let narrative: string | null = null;
    let model: string | null = null;
    if (opts.withNarrative) {
        const r = await generateNarrative(stats, 'weekly');
        narrative = r.text;
        model = r.model;
    }

    return store.upsertSummary({
        kind: 'weekly',
        dateKey: stats.weekKey,
        summary: narrative,
        stats: stats as unknown as Record<string, unknown>,
        model,
        isPartial,
    });
}

export function getCachedDailySummary(store: ActivityStore, dateKey: string): ActivitySummaryRow | null {
    return store.getSummary('daily', dateKey);
}

export function getCachedWeeklySummary(store: ActivityStore, weekKey: string): ActivitySummaryRow | null {
    return store.getSummary('weekly', weekKey);
}
