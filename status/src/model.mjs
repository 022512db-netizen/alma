// The status page's rules, kept apart from storage so they can be tested:
// when a failing probe becomes an incident, what a day's bar shows, and
// what the headline says.

import { OK, DEGRADED, DOWN } from './checks.mjs';

export const HISTORY_DAYS = 90;
export const INCIDENT_DAYS = 14;
// The cron runs every minute; a page whose newest run is older than this says
// the checker itself has stopped rather than showing stale greens.
export const STALE_MS = 5 * 60_000;

/**
 * Feeds one run's state into a service's running state.
 *
 * A single bad run is a blip. Two in a row open an incident that starts at
 * the first of them; the incident keeps the worst state it saw and closes on
 * the first good run.
 *
 * prev: { last, lastTs, open: { start, state } | null } or null for a new service
 * returns { next, opened?, updated?, closed? }
 */
export function advance(prev, state, ts) {
    const p = prev || { last: OK, lastTs: ts, open: null };
    const out = { next: { last: state, lastTs: ts, open: p.open } };
    if (state === OK) {
        if (p.open) {
            out.closed = { ...p.open, end: ts };
            out.next.open = null;
        }
        return out;
    }
    if (p.open) {
        if (state > p.open.state) {
            out.next.open = { ...p.open, state };
            out.updated = out.next.open;
        }
        return out;
    }
    if (p.last !== OK) {
        out.next.open = { start: p.lastTs, state: Math.max(state, p.last) };
        out.opened = out.next.open;
    }
    return out;
}

export function dayKey(ts) {
    return new Date(ts).toISOString().slice(0, 10);
}

/** The last `n` UTC days ending today, oldest first. */
export function lastDays(now, n = HISTORY_DAYS) {
    const today = Date.UTC(new Date(now).getUTCFullYear(), new Date(now).getUTCMonth(), new Date(now).getUTCDate());
    const out = [];
    for (let i = n - 1; i >= 0; i--) out.push(dayKey(today - i * 86_400_000));
    return out;
}

/** Minutes of an incident that fall inside one UTC day. */
function overlapMinutes(inc, day, now) {
    const start = Date.parse(day + 'T00:00:00Z');
    const end = start + 86_400_000;
    const a = Math.max(inc.start, start);
    const b = Math.min(inc.end ?? now, end);
    return b > a ? Math.max(1, Math.round((b - a) / 60_000)) : 0;
}

/**
 * Everything the page and /api/status show.
 *
 * services: SERVICES definitions
 * runs: newest run per service, { svc, ts, state, ms, checks }
 * days: rows { day, svc, n } — how many runs each day had
 * incidents: rows { id, svc, state, start, end|null, note }
 */
export function summarize({ services, runs, days, incidents, now }) {
    const runBySvc = new Map(runs.map(r => [r.svc, r]));
    const dayRows = new Map(days.map(d => [`${d.svc}|${d.day}`, d]));
    const window = lastDays(now);
    const firstDay = window[0];
    const newest = Math.max(0, ...runs.map(r => r.ts));
    const stale = newest > 0 && now - newest > STALE_MS;

    const out = services.map(svc => {
        const run = runBySvc.get(svc.id) || null;
        const mine = incidents.filter(i => i.svc === svc.id);
        const open = mine.find(i => i.end == null) || null;
        const bars = window.map(day => {
            const row = dayRows.get(`${svc.id}|${day}`);
            let downMin = 0;
            let degradedMin = 0;
            for (const inc of mine) {
                if (dayKey(inc.start) > day || (inc.end != null && dayKey(inc.end) < day)) continue;
                const m = overlapMinutes(inc, day, now);
                if (inc.state >= DOWN) downMin += m;
                else degradedMin += m;
            }
            const state = downMin ? DOWN : degradedMin ? DEGRADED : row?.n ? OK : null;
            return { day, state, runs: row?.n || 0, downMin, degradedMin };
        });
        const measured = bars.reduce((s, b) => s + b.runs, 0);
        const downTotal = bars.reduce((s, b) => s + b.downMin, 0);
        const uptime = measured ? Math.max(0, 1 - downTotal / measured) : null;
        const versions = (run?.checks || []).map(c => c.info?.version).filter(Boolean);
        return {
            id: svc.id,
            name: svc.name,
            state: run ? (open ? open.state : OK) : null,
            weight: svc.weight ?? DOWN,
            checkedAt: run?.ts ?? null,
            ms: run?.ms ?? null,
            note: open?.note || null,
            version: versions[0] || null,
            uptime,
            bars,
            since: firstDay,
        };
    });

    const known = out.filter(s => s.state != null);
    const overall = known.length ? Math.max(OK, ...known.map(s => Math.min(s.state, s.weight))) : null;
    const recentFrom = now - INCIDENT_DAYS * 86_400_000;
    const recent = incidents
        .filter(i => i.end == null || i.end >= recentFrom)
        .sort((a, b) => b.start - a.start)
        .map(i => ({
            id: i.id,
            svc: i.svc,
            state: i.state,
            start: i.start,
            end: i.end ?? null,
            minutes: Math.max(1, Math.round(((i.end ?? now) - i.start) / 60_000)),
            note: i.note || null,
        }));

    return { now, checkedAt: newest || null, stale, overall, services: out, incidents: recent };
}

export const STATE_NAMES = ['ok', 'degraded', 'down'];

/** The JSON form: states as words, so a script or the apps can read it without the enum. */
export function toPublicJSON(sum) {
    const word = s => (s == null ? 'unknown' : STATE_NAMES[s]);
    return {
        status: sum.stale ? 'unknown' : word(sum.overall),
        checkedAt: sum.checkedAt ? new Date(sum.checkedAt).toISOString() : null,
        services: sum.services.map(s => ({
            id: s.id,
            name: s.name.en,
            status: sum.stale ? 'unknown' : word(s.state),
            ...(s.version ? { version: s.version } : {}),
            uptime90d: s.uptime == null ? null : Math.round(s.uptime * 100_000) / 1000,
            ...(s.note ? { note: s.note } : {}),
        })),
        incidents: sum.incidents.map(i => ({
            service: i.svc,
            status: word(i.state),
            start: new Date(i.start).toISOString(),
            end: i.end ? new Date(i.end).toISOString() : null,
            ...(i.note ? { note: i.note } : {}),
        })),
    };
}
