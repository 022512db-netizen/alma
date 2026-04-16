/**
 * Activity Analyzer
 *
 * Periodically analyzes closed activity sessions through an LLM to decide:
 *   - Is this session worth remembering (worthMemory / worthKnowledge)?
 *   - What's a useful short title + description?
 *
 * Gated by thresholds so trivial / empty sessions don't waste tokens.
 */

import { generateText } from 'ai';
import { getEffectiveToolModel } from '../tool-model';
import { parseModelString } from '../model-utils';
import { getAIModelByProviderId } from '../ai-model';
import { localEmbeddingService } from '../local-embedding-service';
import { memoryService } from '../memory-service';
import type { ActivityStore, ActivitySessionRow } from './activityStore';

export interface AnalyzerConfig {
    checkIntervalMs: number;
    minDurationMs: number;
    minEventCount: number;
    minSnapshotCount: number;
    minAppCount: number;
    maxOcrChars: number;
    maxEventsInPrompt: number;
    /** Merge adjacent sessions whose gap is under this many ms */
    mergeGapMs: number;
}

export const DEFAULT_ANALYZER_CONFIG: AnalyzerConfig = {
    checkIntervalMs: 5 * 60 * 1000,
    minDurationMs: 30_000,
    minEventCount: 20,
    minSnapshotCount: 3,
    minAppCount: 1,
    maxOcrChars: 6000,
    maxEventsInPrompt: 50,
    mergeGapMs: 5 * 60 * 1000,
};

interface AnalysisResult {
    worth: boolean;
    title: string;
    description: string;
    worthMemory?: boolean;
    worthKnowledge?: boolean;
    isMeeting?: boolean;
}

export class ActivityAnalyzer {
    private timer: NodeJS.Timeout | null = null;
    private running = false;

    constructor(
        private readonly store: ActivityStore,
        private readonly config: AnalyzerConfig = DEFAULT_ANALYZER_CONFIG
    ) {}

    start(): void {
        if (this.timer) return;
        // First pass after 2 minutes
        setTimeout(() => this.runOnce().catch(err => console.error('[ActivityAnalyzer] first pass error:', err)), 120_000);
        this.timer = setInterval(() => {
            this.runOnce().catch(err => console.error('[ActivityAnalyzer] periodic error:', err));
        }, this.config.checkIntervalMs);
    }

    stop(): void {
        if (this.timer) {
            clearInterval(this.timer);
            this.timer = null;
        }
    }

    /** Trigger immediate evaluation of one specific session. */
    async analyzeSession(sessionId: string): Promise<void> {
        const session = this.store.getSession(sessionId);
        if (!session) return;
        await this.processSession(session);
    }

    async runOnce(): Promise<{ processed: number; skipped: number; analyzed: number; failed: number; merged: number }> {
        if (this.running) return { processed: 0, skipped: 0, analyzed: 0, failed: 0, merged: 0 };
        this.running = true;
        let processed = 0,
            skipped = 0,
            analyzed = 0,
            failed = 0;
        let merged = 0;
        try {
            merged = this.mergePendingAdjacent();
            const pending = this.store.listSessions({ analysisStatus: 'pending', limit: 50 });
            for (const session of pending) {
                if (!session.endedAt) continue; // still open
                processed++;
                const result = await this.processSession(session).catch(err => {
                    console.error('[ActivityAnalyzer] session failed:', session.id, err);
                    failed++;
                    return 'failed' as const;
                });
                if (result === 'skipped') skipped++;
                else if (result === 'analyzed') analyzed++;
                await new Promise(r => setTimeout(r, 1500));
            }
            if (processed || merged) {
                console.log(`[ActivityAnalyzer] processed=${processed} analyzed=${analyzed} skipped=${skipped} failed=${failed} merged=${merged}`);
            }
        } finally {
            this.running = false;
        }
        return { processed, skipped, analyzed, failed, merged };
    }

    private async pushToMemory(session: ActivitySessionRow, analysis: AnalysisResult): Promise<void> {
        if (!memoryService.isReady()) return;
        const dur = Math.round((session.durationMs ?? 0) / 60000);
        const apps = session.appNames.join(', ') || '(unknown)';
        const whenISO = new Date(session.startedAt).toISOString();
        const content = `Activity session — ${whenISO}
Title: ${analysis.title}
Description: ${analysis.description}
Apps: ${apps}
Duration: ${dur} min`;

        let embedding: number[] = [];
        try {
            embedding = await localEmbeddingService.generateEmbedding(content);
        } catch (err) {
            console.error('[ActivityAnalyzer] local embedding unavailable, skipping memory push:', err);
            return;
        }
        try {
            await memoryService.addMemory(content, embedding, {
                metadata: {
                    source: 'auto',
                    tags: ['activity', ...(analysis.isMeeting ? ['meeting'] : [])],
                    importance: analysis.worthKnowledge ? 0.8 : 0.6,
                    // Provenance markers (MemoryMetadata allows arbitrary string keys)
                    activitySource: 'activity_session',
                    activitySessionId: session.id,
                },
            });
        } catch (err) {
            console.error('[ActivityAnalyzer] memoryService.addMemory failed:', err);
        }
    }

    /**
     * Merge adjacent pending sessions: if session N ends < mergeGapMs before
     * session N+1 starts AND they share at least one app, fold N+1 into N.
     * Returns the number of merges performed.
     */
    private mergePendingAdjacent(): number {
        const pending = this.store
            .listSessions({ analysisStatus: 'pending', limit: 200 })
            .filter(s => s.endedAt)
            .sort((a, b) => a.startedAt - b.startedAt);
        let merges = 0;
        for (let i = 0; i < pending.length - 1; i++) {
            const a = pending[i];
            const b = pending[i + 1];
            const gap = b.startedAt - (a.endedAt ?? a.startedAt);
            if (gap < 0 || gap > this.config.mergeGapMs) continue;
            const shareApp = a.appNames.some(app => b.appNames.includes(app));
            if (!shareApp && a.appNames.length > 0 && b.appNames.length > 0) continue;
            if (this.store.mergeSessionInto(b.id, a.id)) {
                merges++;
                pending.splice(i + 1, 1);
                i--;
            }
        }
        return merges;
    }

    private async processSession(session: ActivitySessionRow): Promise<'skipped' | 'analyzed' | 'failed'> {
        if (
            (session.durationMs ?? 0) < this.config.minDurationMs &&
            session.eventCount < this.config.minEventCount &&
            session.snapshotCount < this.config.minSnapshotCount
        ) {
            this.store.setSessionAnalysis(session.id, {
                status: 'skipped',
                title: null,
                description: 'Below threshold — not analyzed.',
            });
            return 'skipped';
        }

        const toolModel = await getEffectiveToolModel();
        if (!toolModel.model) {
            this.store.setSessionAnalysis(session.id, {
                status: 'skipped',
                title: null,
                description: 'No tool model configured.',
            });
            return 'skipped';
        }
        const parsed = parseModelString(toolModel.model);
        if (!parsed) {
            this.store.setSessionAnalysis(session.id, { status: 'skipped' });
            return 'skipped';
        }
        const ai = await getAIModelByProviderId(parsed.providerId, parsed.modelId);
        if (!ai) {
            this.store.setSessionAnalysis(session.id, { status: 'skipped' });
            return 'skipped';
        }

        const ocrFrames = this.store.listOcrForSession(session.id, 200);
        const uniqueTexts = dedupeOcrTexts(ocrFrames.map(f => f.text));
        const ocrBody = truncateTo(uniqueTexts.join('\n---\n'), this.config.maxOcrChars);

        const events = this.store.listEvents(session.id, this.config.maxEventsInPrompt);
        const eventSummary = summarizeEvents(events);

        const appList = session.appNames.length ? session.appNames.join(', ') : '(unknown)';
        const durationSec = Math.round((session.durationMs ?? 0) / 1000);

        const systemPrompt = `You analyze user activity sessions captured from screen snapshots.
Decide whether the session is worth remembering as part of the user's working memory.
Respond ONLY with a single JSON object — no prose, no markdown fence.
Shape: {"worth": boolean, "title": string, "description": string, "worthMemory": boolean, "worthKnowledge": boolean, "isMeeting": boolean}.
Guidance:
- "worth" false for idle/meaningless browsing, system idle, transient app switches.
- Title: concise, <= 60 chars, imperative or descriptive ("Reviewing PR #42", "Drafting email to Alex").
- Description: 1-3 sentences, factual, focus on what the user was doing.
- "worthMemory": true when the session reveals durable context, preferences, or decisions worth keeping.
- "worthKnowledge": true if the session surfaces reusable knowledge (docs, APIs, code).
- "isMeeting": true if the apps/content indicate a synchronous meeting (Zoom/Meet/Teams).`;

        const userPrompt = `Session ${session.id}
Started: ${new Date(session.startedAt).toISOString()}
Duration: ${durationSec}s
Apps: ${appList}
Events: ${session.eventCount}  Snapshots: ${session.snapshotCount}

Event sample:
${eventSummary}

OCR text (deduped across frames):
${ocrBody || '(no OCR text)'}`;

        try {
            const result = await generateText({
                model: ai,
                system: systemPrompt,
                prompt: userPrompt,
                maxRetries: 1,
            });

            const analysis = parseAnalysis(result.text);
            if (!analysis) {
                this.store.setSessionAnalysis(session.id, {
                    status: 'failed',
                    error: 'LLM did not return parseable JSON',
                    model: toolModel.model,
                });
                return 'failed';
            }

            if (!analysis.worth) {
                this.store.setSessionAnalysis(session.id, {
                    status: 'not_worth',
                    title: analysis.title || null,
                    description: analysis.description || null,
                    model: toolModel.model,
                    worthMemory: false,
                    worthKnowledge: false,
                    isMeeting: !!analysis.isMeeting,
                });
                return 'analyzed';
            }

            this.store.setSessionAnalysis(session.id, {
                status: 'analyzed',
                title: analysis.title,
                description: analysis.description,
                model: toolModel.model,
                worthMemory: !!analysis.worthMemory,
                worthKnowledge: !!analysis.worthKnowledge,
                isMeeting: !!analysis.isMeeting,
            });

            // If the LLM thought this is worth long-term memory, push into the
            // Alma memory service so Chat can retrieve it via semantic recall.
            if (analysis.worthMemory) {
                this.pushToMemory(session, analysis).catch(err => console.error('[ActivityAnalyzer] memory push failed:', err));
            }

            return 'analyzed';
        } catch (err) {
            this.store.setSessionAnalysis(session.id, {
                status: 'failed',
                error: err instanceof Error ? err.message : String(err),
                model: toolModel.model,
            });
            return 'failed';
        }
    }
}

// ── Helpers ───────────────────────────────────────────────────

function parseAnalysis(text: string): AnalysisResult | null {
    if (!text) return null;
    const stripped = text
        .replace(/```(?:json)?/gi, '')
        .replace(/```/g, '')
        .trim();
    const firstBrace = stripped.indexOf('{');
    const lastBrace = stripped.lastIndexOf('}');
    if (firstBrace === -1 || lastBrace === -1 || lastBrace < firstBrace) return null;
    try {
        const obj = JSON.parse(stripped.slice(firstBrace, lastBrace + 1));
        if (typeof obj !== 'object' || obj === null) return null;
        return {
            worth: !!obj.worth,
            title: typeof obj.title === 'string' ? obj.title.slice(0, 120) : '',
            description: typeof obj.description === 'string' ? obj.description.slice(0, 500) : '',
            worthMemory: !!obj.worthMemory,
            worthKnowledge: !!obj.worthKnowledge,
            isMeeting: !!obj.isMeeting,
        };
    } catch {
        return null;
    }
}

function truncateTo(s: string, maxChars: number): string {
    if (s.length <= maxChars) return s;
    return s.slice(0, maxChars) + '\n… [truncated]';
}

function dedupeOcrTexts(texts: string[]): string[] {
    const out: string[] = [];
    let prev = '';
    for (const raw of texts) {
        const t = raw.trim();
        if (!t) continue;
        if (jaccardSimilarity(t, prev) > 0.9) continue;
        out.push(t);
        prev = t;
    }
    return out;
}

function jaccardSimilarity(a: string, b: string): number {
    if (!a || !b) return 0;
    const ta = new Set(tokenize(a));
    const tb = new Set(tokenize(b));
    if (!ta.size || !tb.size) return 0;
    let inter = 0;
    for (const t of ta) if (tb.has(t)) inter++;
    const union = ta.size + tb.size - inter;
    return union === 0 ? 0 : inter / union;
}

function tokenize(s: string): string[] {
    return s
        .toLowerCase()
        .split(/[^a-z0-9\u4e00-\u9fff]+/)
        .filter(Boolean);
}

interface EventRow {
    timestamp: number;
    kind: string;
    appName: string | null;
    data: Record<string, unknown>;
}

function summarizeEvents(events: EventRow[]): string {
    const lines: string[] = [];
    for (const e of events) {
        const time = new Date(e.timestamp).toISOString().slice(11, 19);
        const app = e.appName ? `[${e.appName}]` : '';
        if (e.kind === 'click') lines.push(`${time} ${app} click`);
        else if (e.kind === 'keypress') lines.push(`${time} ${app} key`);
        else if (e.kind === 'app_focus') lines.push(`${time} ${app} focus`);
        else lines.push(`${time} ${app} ${e.kind}`);
    }
    return lines.slice(0, 40).join('\n');
}
