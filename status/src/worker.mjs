// status.alma.now: a cron probes Alma's services every minute and one
// Durable Object keeps the results (SQLite), so the page can show today's
// state, 90 days of bars and the recent incidents.

import { DurableObject } from 'cloudflare:workers';
import { SERVICES, checkAll } from './checks.mjs';
import { advance, dayKey, lastDays, summarize, toPublicJSON, HISTORY_DAYS } from './model.mjs';
import { pickLang, renderMain, renderPage } from './page.mjs';

const RAW_KEEP_MS = 2 * 86_400_000;
const INCIDENT_KEEP_MS = (HISTORY_DAYS + 10) * 86_400_000;

export class StatusStore extends DurableObject {
    constructor(ctx, env) {
        super(ctx, env);
        this.sql = ctx.storage.sql;
        this.sql.exec(`
            CREATE TABLE IF NOT EXISTS runs (ts INTEGER NOT NULL, svc TEXT NOT NULL, state INTEGER NOT NULL, ms INTEGER, checks TEXT, PRIMARY KEY (svc, ts));
            CREATE TABLE IF NOT EXISTS days (day TEXT NOT NULL, svc TEXT NOT NULL, n INTEGER NOT NULL DEFAULT 0, PRIMARY KEY (svc, day));
            CREATE TABLE IF NOT EXISTS incidents (id INTEGER PRIMARY KEY AUTOINCREMENT, svc TEXT NOT NULL, state INTEGER NOT NULL, start INTEGER NOT NULL, "end" INTEGER, note TEXT);
            CREATE TABLE IF NOT EXISTS svc_state (svc TEXT PRIMARY KEY, last INTEGER NOT NULL, last_ts INTEGER NOT NULL, open_id INTEGER, open_start INTEGER, open_state INTEGER);
        `);
    }

    /** One cron run's results. */
    record(ts, results) {
        for (const r of results) {
            const exists = this.sql.exec('SELECT 1 FROM runs WHERE svc = ? AND ts = ?', r.svc, ts).toArray().length > 0;
            if (exists) continue; // a retried cron delivery
            this.sql.exec('INSERT INTO runs (ts, svc, state, ms, checks) VALUES (?, ?, ?, ?, ?)', ts, r.svc, r.state, r.ms ?? null, JSON.stringify(r.checks || []));
            this.sql.exec('INSERT INTO days (day, svc, n) VALUES (?, ?, 1) ON CONFLICT (svc, day) DO UPDATE SET n = n + 1', dayKey(ts), r.svc);

            const row = this.sql.exec('SELECT * FROM svc_state WHERE svc = ?', r.svc).toArray()[0];
            const prev = row
                ? { last: row.last, lastTs: row.last_ts, open: row.open_id != null ? { id: row.open_id, start: row.open_start, state: row.open_state } : null }
                : null;
            const step = advance(prev, r.state, ts);
            let open = step.next.open;
            if (step.opened) {
                const note = (r.checks || []).filter(c => c.note).map(c => `${c.id}: ${c.note}`).join('; ') || null;
                const id = this.sql.exec('INSERT INTO incidents (svc, state, start, note) VALUES (?, ?, ?, ?) RETURNING id', r.svc, open.state, open.start, note).one().id;
                open = { ...open, id };
            } else if (step.updated) {
                this.sql.exec('UPDATE incidents SET state = ? WHERE id = ?', open.state, open.id);
            } else if (step.closed) {
                this.sql.exec('UPDATE incidents SET "end" = ? WHERE id = ?', step.closed.end, step.closed.id);
            }
            this.sql.exec(
                `INSERT INTO svc_state (svc, last, last_ts, open_id, open_start, open_state) VALUES (?, ?, ?, ?, ?, ?)
                 ON CONFLICT (svc) DO UPDATE SET last = excluded.last, last_ts = excluded.last_ts, open_id = excluded.open_id, open_start = excluded.open_start, open_state = excluded.open_state`,
                r.svc,
                r.state,
                ts,
                open?.id ?? null,
                open?.start ?? null,
                open?.state ?? null,
            );
        }
        this.sql.exec('DELETE FROM runs WHERE ts < ?', ts - RAW_KEEP_MS);
        this.sql.exec('DELETE FROM days WHERE day < ?', lastDays(ts, HISTORY_DAYS + 10)[0]);
        this.sql.exec('DELETE FROM incidents WHERE "end" IS NOT NULL AND "end" < ?', ts - INCIDENT_KEEP_MS);
    }

    summary(now) {
        const runs = this.sql
            .exec('SELECT r.ts, r.svc, r.state, r.ms, r.checks FROM runs r JOIN (SELECT svc, MAX(ts) AS ts FROM runs GROUP BY svc) m ON r.svc = m.svc AND r.ts = m.ts')
            .toArray()
            .map(r => ({ ...r, checks: JSON.parse(r.checks || '[]') }));
        const days = this.sql.exec('SELECT day, svc, n FROM days WHERE day >= ?', lastDays(now)[0]).toArray();
        const incidents = this.sql
            .exec('SELECT id, svc, state, start, "end" AS "end", note FROM incidents WHERE "end" IS NULL OR "end" >= ?', now - HISTORY_DAYS * 86_400_000)
            .toArray();
        return summarize({ services: SERVICES, runs, days, incidents, now });
    }
}

const store = env => env.STORE.get(env.STORE.idFromName('global'));

const HTML_HEADERS = {
    'content-type': 'text/html; charset=utf-8',
    'cache-control': 'no-cache',
    'x-content-type-options': 'nosniff',
    'referrer-policy': 'strict-origin-when-cross-origin',
};

export default {
    async fetch(request, env) {
        const url = new URL(request.url);
        if (request.method !== 'GET' && request.method !== 'HEAD') return new Response('Method not allowed', { status: 405 });
        if (url.pathname === '/healthz') return new Response('ok');

        if (url.pathname === '/api/status') {
            const sum = await store(env).summary(Date.now());
            return new Response(JSON.stringify(toPublicJSON(sum), null, 2), {
                headers: { 'content-type': 'application/json', 'access-control-allow-origin': '*', 'cache-control': 'public, max-age=30' },
            });
        }

        if (url.pathname === '/') {
            const lang = pickLang(request.url, request.headers.get('accept-language'));
            const sum = await store(env).summary(Date.now());
            const html = url.searchParams.get('part') === 'main' ? renderMain(sum, lang) : renderPage(sum, lang);
            return new Response(html, { headers: { ...HTML_HEADERS, vary: 'accept-language' } });
        }

        return new Response('Not found', { status: 404 });
    },

    async scheduled(controller, env, ctx) {
        const results = await checkAll({
            fetch: (u, init) => fetch(u, init),
            turnKey: { id: env.TURN_KEY_ID, token: env.TURN_KEY_API_TOKEN },
            now: () => Date.now(),
            sleep: ms => new Promise(r => setTimeout(r, ms)),
        });
        await store(env).record(controller.scheduledTime, results);
    },
};
