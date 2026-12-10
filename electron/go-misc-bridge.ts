// go-bridge(activity, B34): the activity-recorder read routes Go serves
// (server-go/PLAN.md "B34 design" §1) read the shared SQLite file
// themselves; the recorder, analyzer and embedder stay here, the tables'
// only writers. This endpoint answers the in-memory state those routes
// branch on, after the lazy init the semantic route runs. It always answers
// 200 with an explicit shape, so a non-200 means "bridge failed" to Go.

import type express from 'express';

export interface GoActivityHost {
    /** ensureActivityServices(); it throws when the database is not open. */
    ensure: () => void;
    hasStore: () => boolean;
    /** getStatus() of the recorder service, or null when none exists. */
    recorderStatus: () => Record<string, unknown> | null;
    /** G23: ensure() for a process Go stood in for while it was idle: the
     *  recorder is built from `build` (the settings section Go built it
     *  from) instead of today's section, and follows each of `follow` in
     *  turn, as the eager recorder followed the settings writes since. */
    prime?: (build: Record<string, unknown>, follow: object[]) => void;
    /** B87a: the recorder's native half (after ensure()). */
    updateConfig: (config: Record<string, unknown>) => void | Promise<void>;
    start: () => void;
    /** `?.stop()` of the recorder, analyzer and embedder; no ensure. */
    stop: () => void;
    /** Electron's systemPreferences (macOS). */
    permissions: () => Promise<{ screen: string; accessibility: boolean }>;
    /** B87b: the Go analyzer's memory push (pushActivityMemory with the tool
     *  model rebuilt from its string). Runs after the reply. */
    pushMemory?: (push: GoActivityMemoryPush) => Promise<void>;
    /** G24 (the recorder in Go, ALMA_GO_ACTIVITY_RECORDER): one embedder
     *  pass, passes until nothing is pending, and the analyzer's attempt()
     *  on a session Go's analyzer deferred (null: no such session). */
    embedPass?: () => Promise<{ embedded: number }>;
    embedDrain?: () => Promise<{ embedded: number }>;
    analyzeAttempt?: (sessionId: string) => Promise<string | null>;
    /** G212: a Go-built turn's activity part: the past activity the local
     *  embedding model finds relevant to the typed input (null: none, or
     *  the model not loaded). No ensure: the turn's own check reads the
     *  services as they are. With goAnswer (G264): Go ran the search with
     *  its own model; keep that answer for the turn instead. */
    relevant?: (userInput: string, goAnswer?: string | null) => Promise<string | null>;
}

export interface GoActivityMemoryPush {
    sessionId: string;
    project: string | null;
    model: string;
    candidates: Array<{ type: 'project' | 'feedback' | 'reference' | 'user'; content: string; why?: string }>;
}

const CANDIDATE_TYPES = new Set(['project', 'feedback', 'reference', 'user']);

function parseMemoryPush(b: any): GoActivityMemoryPush | null {
    if (!b || typeof b.sessionId !== 'string' || typeof b.model !== 'string') return null;
    if (b.project !== null && typeof b.project !== 'string') return null;
    if (!Array.isArray(b.candidates)) return null;
    for (const c of b.candidates) {
        if (!c || !CANDIDATE_TYPES.has(c.type) || typeof c.content !== 'string') return null;
        if (c.why !== undefined && typeof c.why !== 'string') return null;
    }
    return b as GoActivityMemoryPush;
}

const message = (error: unknown) => (error instanceof Error ? error.message : String(error));

export function registerMiscGoBridge(app: express.Express, authorized: (req: express.Request) => boolean, activity: GoActivityHost): void {
    app.post('/__alma_go/activity/state', (req, res) => {
        if (!authorized(req)) return res.status(403).end();
        let ensureError: string | null = null;
        const isObject = (v: unknown): v is Record<string, unknown> => !!v && typeof v === 'object';
        const build: unknown = req.body?.prime?.build;
        const follow: unknown = req.body?.prime?.follow;
        const primed = isObject(build) && !Array.isArray(build) && Array.isArray(follow) && follow.every(isObject) ? { build, follow } : null;
        if (req.body?.ensure === true) {
            try {
                if (primed && activity.prime) activity.prime(primed.build, primed.follow);
                else activity.ensure();
            } catch (error) {
                ensureError = message(error);
            }
        }
        try {
            const status = activity.recorderStatus();
            // Go reads totalBytes and sessionCount from the database itself.
            if (status) {
                delete status.totalBytes;
                delete status.sessionCount;
            }
            res.json({ ensureError, store: activity.hasStore(), recorder: status });
        } catch (error) {
            res.status(500).json({ error: message(error) });
        }
    });

    // go-bridge(activity, B87a): Go merges and normalizes the config, writes
    // the summaries and deletes sessions; these ops are what only this
    // process can do. ensureError: nothing ran (Go hands the route back);
    // error: the op itself threw.
    app.post('/__alma_go/activity/control', async (req, res) => {
        if (!authorized(req)) return res.status(403).end();
        const op = req.body?.op;
        if (op === 'update-config' || op === 'start' || op === 'embed-pass' || op === 'embed-drain' || op === 'analyze-attempt') {
            try {
                activity.ensure();
            } catch (error) {
                return res.json({ ensureError: message(error) });
            }
        }
        try {
            if (op === 'update-config') {
                await activity.updateConfig(req.body.config ?? {});
            } else if (op === 'start') {
                activity.start();
            } else if (op === 'stop') {
                activity.stop();
            } else if (op === 'permissions') {
                return res.json(await activity.permissions());
            } else if ((op === 'embed-pass' || op === 'embed-drain') && activity.embedPass && activity.embedDrain) {
                return res.json(await (op === 'embed-pass' ? activity.embedPass() : activity.embedDrain()));
            } else if (op === 'analyze-attempt' && activity.analyzeAttempt && typeof req.body.sessionId === 'string') {
                return res.json({ result: await activity.analyzeAttempt(req.body.sessionId) });
            } else if (op === 'relevant' && activity.relevant && typeof req.body.userInput === 'string') {
                const goAnswer: unknown = req.body.answer;
                if (goAnswer !== undefined && goAnswer !== null && typeof goAnswer !== 'string') {
                    return res.status(400).json({ error: 'bad answer' });
                }
                return res.json({ relevant: await activity.relevant(req.body.userInput, goAnswer as string | null | undefined) });
            } else {
                return res.status(400).json({ error: `unknown op ${String(op)}` });
            }
            res.json({ ok: true });
        } catch (error) {
            res.json({ error: message(error) });
        }
    });
    app.post('/__alma_go/activity/memory-push', (req, res) => {
        if (!authorized(req)) return res.status(403).end();
        const push = parseMemoryPush(req.body);
        if (!push) return res.status(400).json({ error: 'bad memory push' });
        res.json({ ok: true });
        if (!activity.pushMemory) return;
        activity.pushMemory(push).catch(err => console.error('[ActivityAnalyzer] memory push failed:', err));
    });
}

/**
 * go-bridge(activity, B87a): with ALMA_GO_ACTIVITY_URL the recorder's
 * day-rollover summary is generated in Go. false when Go handed it back
 * (the caller runs generateDailySummary itself).
 */
export async function goDailySummary(goUrl: string, post: (base: string, path: string, body: unknown) => Promise<unknown>, dateKey: string): Promise<boolean> {
    const r = (await post(goUrl, '/__alma_go/activity-node', { op: 'daily-summary', dateKey })) as { ok?: boolean; defer?: boolean };
    return r?.ok === true;
}
