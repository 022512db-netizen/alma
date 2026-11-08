/**
 * Thread-brief HTTP surface.
 *
 * The approval boundary lives here. Everything the background pipeline does
 * on its own is reversible and small: a brief row, one inbox → todo tag, an
 * open suggestion. The routes that actually change the user's structure —
 * accepting a project draft — are only reachable from an explicit click, and
 * re-derive what they write server-side rather than trusting the client's
 * copy of the draft.
 */
import type { Application, Request, Response } from 'express';

import { databaseService } from '../database-sqlite';
import { DEFAULT_CONFIG, ensureEnabledAt, getBrief, getEnabledAt, getThreadBriefConfig, normalizeConfig, requestThreadBrief, type Broadcast } from './service';
import { acceptSuggestion, dismissSuggestion, listOpenSuggestions, reviseSuggestion, rowToSuggestion } from './projects';

const MAX_BACKFILL = 50;

export function registerThreadBriefRoutes(app: Application, deps: { broadcast: Broadcast }): void {
    // --- Config: the user's dials over a per-turn small-model spender ---

    app.get('/api/thread-briefs/config', (_req: Request, res: Response) => {
        res.json({ config: getThreadBriefConfig(), defaults: DEFAULT_CONFIG, enabledAt: getEnabledAt() });
    });

    app.put('/api/thread-briefs/config', (req: Request, res: Response) => {
        try {
            const next = normalizeConfig((req.body ?? {}) as Record<string, unknown>);
            const raw = databaseService.getSettings();
            const parsed = raw ? JSON.parse(raw.settingsData) : {};
            parsed.threadBrief = next;
            databaseService.saveSettings(JSON.stringify(parsed));
            // Switching it on is what starts the clock — threads created from
            // here on are in scope, the pile behind them is not.
            if (next.enabled) ensureEnabledAt();
            deps.broadcast('thread_brief_config_changed', next);
            res.json({ config: next });
        } catch (err) {
            res.status(500).json({ error: err instanceof Error ? err.message : String(err) });
        }
    });

    // --- Briefs ---

    app.get('/api/thread-briefs/:threadId', (req: Request, res: Response) => {
        const row = databaseService.getThreadBrief(req.params.threadId);
        res.json({ brief: getBrief(req.params.threadId), updatedAt: row?.updated_at ?? null });
    });

    /**
     * History backfill. The automatic path deliberately cannot see threads
     * that predate the feature; this is the user pointing at the ones they
     * want read. Explicit, bounded, and never implicit.
     */
    app.post('/api/thread-briefs/backfill', (req: Request, res: Response) => {
        const ids = Array.isArray(req.body?.threadIds) ? (req.body.threadIds as unknown[]).map(String).slice(0, MAX_BACKFILL) : [];
        if (!ids.length) return res.status(400).json({ error: 'threadIds is required' });
        const queued: string[] = [];
        const skipped: Array<{ threadId: string; reason: string }> = [];
        for (const id of ids) {
            const reason = requestThreadBrief(id, deps.broadcast);
            if (reason) skipped.push({ threadId: id, reason });
            else queued.push(id);
        }
        res.json({ queued, skipped });
    });

    // --- Project suggestions ---

    app.get('/api/project-suggestions', (_req: Request, res: Response) => {
        res.json({ suggestions: listOpenSuggestions() });
    });

    app.get('/api/project-suggestions/:id', (req: Request, res: Response) => {
        const row = databaseService.getProjectSuggestion(req.params.id);
        if (!row) return res.status(404).json({ error: 'not found' });
        res.json(rowToSuggestion(row));
    });

    /** The user arguing with the card: "这两段不是同一件事" / "重点理解偏了". */
    app.post('/api/project-suggestions/:id/revise', async (req: Request, res: Response) => {
        const feedback = typeof req.body?.feedback === 'string' ? req.body.feedback.trim() : '';
        if (!feedback) return res.status(400).json({ error: 'feedback is required' });
        try {
            const revised = await reviseSuggestion(req.params.id, feedback, deps.broadcast);
            if (!revised) return res.status(409).json({ error: 'could not revise this suggestion' });
            res.json(revised);
        } catch (err) {
            res.status(500).json({ error: err instanceof Error ? err.message : String(err) });
        }
    });

    app.post('/api/project-suggestions/:id/dismiss', (req: Request, res: Response) => {
        const dismissed = dismissSuggestion(req.params.id, deps.broadcast);
        if (!dismissed) return res.status(404).json({ error: 'not found' });
        if (dismissed === 'accepted') return res.status(409).json({ error: 'suggestion already accepted' });
        res.json(dismissed);
    });

    /** Confirm. Links threads and creates the folder; never migrates files. */
    app.post('/api/project-suggestions/:id/accept', (req: Request, res: Response) => {
        try {
            const result = acceptSuggestion(
                req.params.id,
                {
                    name: typeof req.body?.name === 'string' ? req.body.name : undefined,
                    location: typeof req.body?.location === 'string' ? req.body.location : undefined,
                    brief: typeof req.body?.brief === 'string' ? req.body.brief : undefined,
                    focus: typeof req.body?.focus === 'string' ? req.body.focus : undefined,
                    threadIds: Array.isArray(req.body?.threadIds) ? (req.body.threadIds as unknown[]).map(String) : undefined,
                },
                deps.broadcast
            );
            if (!result) return res.status(409).json({ error: 'could not accept this suggestion' });
            res.json(result);
        } catch (err) {
            res.status(500).json({ error: err instanceof Error ? err.message : String(err) });
        }
    });
}
