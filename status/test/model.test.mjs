import test from 'node:test';
import assert from 'node:assert/strict';
import { OK, DEGRADED, DOWN, SERVICES } from '../src/checks.mjs';
import { advance, lastDays, summarize, toPublicJSON, STALE_MS } from '../src/model.mjs';

const MIN = 60_000;
const T0 = Date.parse('2026-12-22T10:00:00Z');

function feed(states, start = T0) {
    let s = null;
    const events = [];
    states.forEach((st, i) => {
        const step = advance(s, st, start + i * MIN);
        s = step.next;
        if (step.opened) events.push(['open', step.opened.start, step.opened.state]);
        if (step.updated) events.push(['update', step.updated.state]);
        if (step.closed) events.push(['close', step.closed.start, step.closed.end]);
    });
    return { state: s, events };
}

test('one bad run is a blip, not an incident', () => {
    const { events, state } = feed([OK, DOWN, OK, OK]);
    assert.deepEqual(events, []);
    assert.equal(state.open, null);
});

test('two bad runs open an incident that starts at the first, and a good run closes it', () => {
    const { events } = feed([OK, DOWN, DOWN, DOWN, OK]);
    assert.deepEqual(events, [
        ['open', T0 + MIN, DOWN],
        ['close', T0 + MIN, T0 + 4 * MIN],
    ]);
});

test('an incident keeps its worst state', () => {
    const { events } = feed([DEGRADED, DEGRADED, DOWN, DEGRADED, OK]);
    assert.deepEqual(events, [
        ['open', T0, DEGRADED],
        ['update', DOWN],
        ['close', T0, T0 + 4 * MIN],
    ]);
});

test('a degraded run then a down run opens as down', () => {
    const { events } = feed([DEGRADED, DOWN]);
    assert.deepEqual(events, [['open', T0, DOWN]]);
});

test('lastDays ends today, oldest first', () => {
    const days = lastDays(Date.parse('2026-12-22T23:59:00Z'), 3);
    assert.deepEqual(days, ['2026-12-20', '2026-12-21', '2026-12-22']);
});

function run(svc, state, ts, extra = {}) {
    return { svc, state, ts, ms: 100, checks: [], ...extra };
}

test('summary: all good', () => {
    const now = T0;
    const runs = SERVICES.map(s => run(s.id, OK, now - 30_000));
    const days = SERVICES.map(s => ({ svc: s.id, day: '2026-12-22', n: 600 }));
    const sum = summarize({ services: SERVICES, runs, days, incidents: [], now });
    assert.equal(sum.overall, OK);
    assert.equal(sum.stale, false);
    for (const s of sum.services) {
        assert.equal(s.state, OK);
        assert.equal(s.uptime, 1);
        assert.equal(s.bars.length, 90);
        assert.equal(s.bars.at(-1).state, OK);
        assert.equal(s.bars.at(-2).state, null); // no data the day before
    }
    assert.equal(toPublicJSON(sum).status, 'ok');
});

test('summary: a run that failed once (no incident) still reads as ok', () => {
    const now = T0;
    const runs = SERVICES.map(s => run(s.id, s.id === 'relay' ? DOWN : OK, now));
    const sum = summarize({ services: SERVICES, runs, days: [], incidents: [], now });
    assert.equal(sum.services.find(s => s.id === 'relay').state, OK);
    assert.equal(sum.overall, OK);
});

test('summary: an open relay incident makes the page say down, and counts against uptime', () => {
    const now = T0;
    const runs = SERVICES.map(s => run(s.id, s.id === 'relay' ? DOWN : OK, now));
    const days = SERVICES.map(s => ({ svc: s.id, day: '2026-12-22', n: 600 }));
    const incidents = [{ id: 1, svc: 'relay', state: DOWN, start: now - 6 * MIN, end: null, note: 'healthz: timed out' }];
    const sum = summarize({ services: SERVICES, runs, days, incidents, now });
    const relay = sum.services.find(s => s.id === 'relay');
    assert.equal(relay.state, DOWN);
    assert.equal(relay.bars.at(-1).state, DOWN);
    assert.equal(relay.bars.at(-1).downMin, 6);
    assert.equal(relay.uptime, 1 - 6 / 600);
    assert.equal(sum.overall, DOWN);
    assert.equal(sum.incidents[0].minutes, 6);
    const json = toPublicJSON(sum);
    assert.equal(json.status, 'down');
    assert.equal(json.services.find(s => s.id === 'relay').note, 'healthz: timed out');
    assert.equal(json.incidents[0].end, null);
});

test('summary: TURN down is its own row down, but only degrades the headline', () => {
    const now = T0;
    const runs = SERVICES.map(s => run(s.id, s.id === 'turn' ? DOWN : OK, now));
    const incidents = [{ id: 1, svc: 'turn', state: DOWN, start: now - 3 * 3600_000, end: null }];
    const sum = summarize({ services: SERVICES, runs, days: [], incidents, now });
    assert.equal(sum.services.find(s => s.id === 'turn').state, DOWN);
    assert.equal(sum.overall, DEGRADED);
});

test('summary: an incident across midnight lands on both days', () => {
    const now = Date.parse('2026-12-22T00:30:00Z');
    const incidents = [{ id: 1, svc: 'relay', state: DOWN, start: Date.parse('2026-12-21T23:50:00Z'), end: Date.parse('2026-12-22T00:20:00Z') }];
    const sum = summarize({ services: SERVICES, runs: [run('relay', OK, now)], days: [], incidents, now });
    const bars = sum.services.find(s => s.id === 'relay').bars;
    assert.equal(bars.at(-1).downMin, 20);
    assert.equal(bars.at(-2).downMin, 10);
});

test('summary: a checker that stopped says so instead of showing old greens', () => {
    const now = T0;
    const runs = SERVICES.map(s => run(s.id, OK, now - STALE_MS - MIN));
    const sum = summarize({ services: SERVICES, runs, days: [], incidents: [], now });
    assert.equal(sum.stale, true);
    assert.equal(toPublicJSON(sum).status, 'unknown');
});

test('summary: nothing recorded yet', () => {
    const sum = summarize({ services: SERVICES, runs: [], days: [], incidents: [], now: T0 });
    assert.equal(sum.overall, null);
    assert.equal(sum.checkedAt, null);
    assert.equal(toPublicJSON(sum).status, 'unknown');
});

test('summary: incidents older than 14 days leave the list but stay in the bars', () => {
    const now = T0;
    const old = { id: 1, svc: 'relay', state: DOWN, start: now - 20 * 86_400_000, end: now - 20 * 86_400_000 + 5 * MIN };
    const sum = summarize({ services: SERVICES, runs: [run('relay', OK, now)], days: [], incidents: [old], now });
    assert.equal(sum.incidents.length, 0);
    assert.equal(sum.services.find(s => s.id === 'relay').bars.find(b => b.downMin).downMin, 5);
});
