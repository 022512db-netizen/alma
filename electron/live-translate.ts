import { createHash } from 'node:crypto';
import type { Application, Request, Response } from 'express';
import type Database from 'better-sqlite3';

/**
 * Live translation of agent output (Alma Chat and Herdr Chat, desktop and
 * phones).
 *
 * Clients cut a reply into finished markdown blocks (paragraphs, headings,
 * list items, quotes; never code fences) with the same rules on every
 * platform, and send only the blocks they have not seen. This route answers
 * each block from the `live_translations` table when it can and asks the
 * translation model for the rest in one batch, so:
 * - a block is paid for once, whichever device asked first;
 * - reopening a thread (or restarting the app) costs no tokens;
 * - two devices asking for the same block at once share one model call.
 *
 * Failures answer `null` for the block: the client keeps showing the original
 * and never shows an error.
 */

export interface LiveTranslateSettings {
    mode?: 'original' | 'translation' | 'bilingual';
    target?: string;
    model?: string;
}

export interface LiveTranslateDeps {
    sqlite: () => Database.Database | null;
    settings: () => LiveTranslateSettings;
    /** One model call; `model` is providerId:modelId, or null for the tool model. */
    generate: (model: string | null, system: string, prompt: string, signal: AbortSignal) => Promise<{ text: string | null; model: string | null }>;
    log?: (line: string) => void;
}

const TARGETS: Record<string, string> = {
    'zh-Hans': 'Simplified Chinese (简体中文)',
    'zh-Hant': 'Traditional Chinese (繁體中文)',
    ja: 'Japanese',
    ko: 'Korean',
    en: 'English',
    es: 'Spanish',
    fr: 'French',
    de: 'German',
};

export function liveTargetName(code: string | undefined): string {
    return TARGETS[code || 'zh-Hans'] ?? TARGETS['zh-Hans'];
}

export const MAX_SEGMENTS = 40;
export const MAX_CHARS = 16000;
const TIMEOUT_MS = 25000;

export function cacheKey(target: string, segment: string): string {
    return createHash('sha256').update(`${target}\u0000${segment.trim()}`).digest('hex').slice(0, 40);
}

export function liveTranslateSystem(target: string): string {
    return [
        `You translate chunks of an AI coding agent's reply into ${target} for a reader who follows along while it is written.`,
        'Input: a JSON array of strings; each is one markdown block (a paragraph, a heading, a list item or a quote), in order.',
        'Output: ONLY a JSON array of strings with the SAME length and order, each the translation of the input at that index.',
        'Keep the markdown of each block: heading hashes, list markers and numbers, quote markers, **bold**, *italics* and links.',
        'Never translate anything inside `backticks`, file paths, URLs, command lines, flags, code identifiers, version numbers, error messages or log lines: copy them exactly.',
        'Translate naturally, the way a senior engineer writes; keep technical terms that are usually left in English (API, commit, PR, token…).',
        `If a block is already in ${target}, return it unchanged. Never add notes, never merge or split blocks, no code fences around the output.`,
    ].join(' ');
}

/** Parse the model's JSON array strictly (same count) or give up. */
export function parseTranslations(raw: string | null, count: number): (string | null)[] | null {
    if (!raw) return null;
    const cleaned = raw
        .replace(/^```(?:json)?\s*/i, '')
        .replace(/```\s*$/, '')
        .trim();
    let parsed: unknown;
    try {
        parsed = JSON.parse(cleaned);
    } catch {
        const start = cleaned.indexOf('[');
        const end = cleaned.lastIndexOf(']');
        if (start === -1 || end <= start) return count === 1 && cleaned ? [cleaned] : null;
        try {
            parsed = JSON.parse(cleaned.slice(start, end + 1));
        } catch {
            return null;
        }
    }
    if (!Array.isArray(parsed) || parsed.length !== count) return null;
    return parsed.map(t => (typeof t === 'string' && t.trim() ? t : null));
}

export function ensureLiveTranslationsTable(db: Database.Database): void {
    db.exec(`
        CREATE TABLE IF NOT EXISTS live_translations (
            key TEXT PRIMARY KEY,
            target TEXT NOT NULL,
            source TEXT NOT NULL,
            translation TEXT NOT NULL,
            model TEXT,
            created_at INTEGER NOT NULL,
            used_at INTEGER NOT NULL
        )
    `);
    db.exec('CREATE INDEX IF NOT EXISTS idx_live_translations_used ON live_translations(used_at)');
}

/** Rows kept; the oldest-used are dropped past this (a row is ~1 KB). */
const KEEP_ROWS = 50000;

export function createLiveTranslator(deps: LiveTranslateDeps) {
    const inflight = new Map<string, Promise<string | null>>();
    let ready: Database.Database | null = null;
    let writes = 0;
    const log = deps.log ?? ((line: string) => console.log(line));

    const db = (): Database.Database | null => {
        const d = deps.sqlite();
        if (d && d !== ready) {
            try {
                ensureLiveTranslationsTable(d);
                ready = d;
            } catch (err) {
                console.warn('[LiveTranslate] cache table unavailable:', err instanceof Error ? err.message : err);
                return null;
            }
        }
        return d;
    };

    const lookup = (keys: string[]): Map<string, string> => {
        const out = new Map<string, string>();
        const d = db();
        if (!d || !keys.length) return out;
        try {
            const sel = d.prepare(`SELECT key, translation FROM live_translations WHERE key IN (${keys.map(() => '?').join(',')})`);
            for (const row of sel.all(...keys) as { key: string; translation: string }[]) out.set(row.key, row.translation);
            if (out.size) {
                d.prepare(`UPDATE live_translations SET used_at = ? WHERE key IN (${[...out.keys()].map(() => '?').join(',')})`).run(Date.now(), ...out.keys());
            }
        } catch (err) {
            console.warn('[LiveTranslate] cache read failed:', err instanceof Error ? err.message : err);
        }
        return out;
    };

    const store = (rows: { key: string; target: string; source: string; translation: string; model: string | null }[]) => {
        const d = db();
        if (!d || !rows.length) return;
        try {
            const ins = d.prepare(
                'INSERT OR REPLACE INTO live_translations (key, target, source, translation, model, created_at, used_at) VALUES (?, ?, ?, ?, ?, ?, ?)'
            );
            const now = Date.now();
            d.transaction(() => {
                for (const r of rows) ins.run(r.key, r.target, r.source, r.translation, r.model, now, now);
            })();
            writes += rows.length;
            if (writes > 500) {
                writes = 0;
                d.prepare('DELETE FROM live_translations WHERE key IN (SELECT key FROM live_translations ORDER BY used_at DESC LIMIT -1 OFFSET ?)').run(
                    KEEP_ROWS
                );
            }
        } catch (err) {
            console.warn('[LiveTranslate] cache write failed:', err instanceof Error ? err.message : err);
        }
    };

    /**
     * Translate `segments` into the configured target. Returns one entry per
     * segment: the translation, or null when it could not be had.
     */
    async function translate(
        segments: string[],
        opts: { target?: string } = {}
    ): Promise<{ translations: (string | null)[]; hits: number; model: string | null }> {
        const settings = deps.settings();
        const targetCode = opts.target || settings.target || 'zh-Hans';
        const target = liveTargetName(targetCode);
        const started = Date.now();
        const keys = segments.map(s => cacheKey(targetCode, s));
        const cached = lookup([...new Set(keys)]);
        const out: (string | null)[] = keys.map(k => cached.get(k) ?? null);
        const hits = out.filter(t => t !== null).length;

        // Misses: share a call already running for the same block, ask for the rest.
        const waits: Promise<void>[] = [];
        const ask: { key: string; source: string; at: number[] }[] = [];
        const askIdx = new Map<string, number>();
        keys.forEach((k, i) => {
            if (out[i] !== null) return;
            const running = inflight.get(k);
            if (running) {
                waits.push(running.then(t => void (out[i] = t)));
                return;
            }
            const j = askIdx.get(k);
            if (j !== undefined) ask[j].at.push(i);
            else {
                askIdx.set(k, ask.length);
                ask.push({ key: k, source: segments[i].trim(), at: [i] });
            }
        });

        const used = { model: null as string | null };
        if (ask.length) {
            const call = (async (): Promise<(string | null)[]> => {
                try {
                    const res = await deps.generate(
                        settings.model || null,
                        liveTranslateSystem(target),
                        JSON.stringify(ask.map(a => a.source)),
                        AbortSignal.timeout(TIMEOUT_MS)
                    );
                    used.model = res.model;
                    return parseTranslations(res.text, ask.length) ?? ask.map(() => null);
                } catch (err) {
                    console.warn('[LiveTranslate] model call failed:', err instanceof Error ? err.message : err);
                    return ask.map(() => null);
                }
            })();
            ask.forEach((a, n) => {
                const p = call.then(r => r[n]);
                inflight.set(a.key, p);
                void p.finally(() => inflight.delete(a.key));
            });
            const got = await call;
            const rows: Parameters<typeof store>[0] = [];
            ask.forEach((a, n) => {
                const t = got[n];
                for (const i of a.at) out[i] = t;
                if (t) rows.push({ key: a.key, target: targetCode, source: a.source, translation: t, model: used.model });
            });
            store(rows);
        }
        await Promise.all(waits);

        const failed = out.filter(t => t === null).length;
        log(
            `[LiveTranslate] ${segments.length} block(s) → ${targetCode}: ${hits} cache hit(s), ${ask.length} translated${
                used.model ? ` by ${used.model}` : ''
            }, ${waits.length} shared, ${failed} failed, ${Date.now() - started}ms`
        );
        return { translations: out, hits, model: used.model };
    }

    return { translate };
}

export function registerLiveTranslateRoutes(app: Application, deps: LiveTranslateDeps) {
    const translator = createLiveTranslator(deps);
    app.post('/api/translate/live', async (req: Request, res: Response) => {
        const body = (req.body ?? {}) as { segments?: unknown; target?: unknown };
        // Answers line up with the segments by index, so none may be dropped.
        const segments = Array.isArray(body.segments) ? body.segments : [];
        if (!segments.length || !segments.every((s): s is string => typeof s === 'string' && s.trim() !== '')) {
            return res.status(400).json({ error: 'segments must be non-empty strings' });
        }
        if (segments.length > MAX_SEGMENTS || segments.reduce((n, s) => n + s.length, 0) > MAX_CHARS) {
            return res.status(413).json({ error: 'too much text in one request' });
        }
        const target = typeof body.target === 'string' && body.target.trim() ? body.target.trim().slice(0, 16) : undefined;
        try {
            const result = await translator.translate(segments, { target });
            return res.json(result);
        } catch (err) {
            return res.status(500).json({ error: err instanceof Error ? err.message : String(err) });
        }
    });
    return translator;
}
