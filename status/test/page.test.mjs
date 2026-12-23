import test from 'node:test';
import assert from 'node:assert/strict';
import { OK, DOWN, SERVICES } from '../src/checks.mjs';
import { summarize } from '../src/model.mjs';
import { duration, percent, pickLang, renderPage, renderMain } from '../src/page.mjs';

const now = Date.parse('2026-12-22T15:00:00Z');
const runs = SERVICES.map(s => ({ svc: s.id, state: s.id === 'turn' ? DOWN : OK, ts: now - 20_000, ms: 90, checks: [] }));
const days = SERVICES.map(s => ({ svc: s.id, day: '2026-12-22', n: 900 }));
const incidents = [{ id: 7, svc: 'turn', state: DOWN, start: now - 125 * 60_000, end: null, note: 'credentials: HTTP 503' }];
const sum = summarize({ services: SERVICES, runs, days, incidents, now });

test('pickLang: query beats header, zh header gives zh, else en', () => {
    assert.equal(pickLang('https://s/?lang=en', 'zh-CN,zh'), 'en');
    assert.equal(pickLang('https://s/', 'zh-CN,zh;q=0.9'), 'zh');
    assert.equal(pickLang('https://s/', 'en-US'), 'en');
    assert.equal(pickLang('https://s/', null), 'en');
});

test('duration and percent', () => {
    const zh = { min: '{n} 分钟', hour: '{n} 小时', day: '{n} 天' };
    assert.equal(duration(3, zh), '3 分钟');
    assert.equal(duration(125, zh), '2 小时 5 分钟');
    assert.equal(duration(120, zh), '2 小时');
    assert.equal(duration(3 * 1440 + 61, zh), '3 天 1 小时');
    assert.equal(percent(1), '100%');
    assert.equal(percent(0.99999), '99.99%');
    assert.equal(percent(null), '');
});

test('zh page: headline, rows, ongoing incident, local network probe', () => {
    const html = renderPage(sum, 'zh');
    assert.match(html, /<html lang="zh-CN">/);
    assert.match(html, /部分服务降级/);
    assert.match(html, /远程访问中继/);
    assert.match(html, /实时画面中转（TURN）/);
    assert.match(html, /已持续 2 小时 5 分钟/);
    assert.match(html, /进行中/);
    assert.match(html, /你的网络/);
    assert.match(html, /relay\.alma\.now\/healthz/);
    assert.equal((html.match(/<li class="svc"/g) || []).length, SERVICES.length);
    assert.equal((html.match(/<i class=/g) || []).length, SERVICES.length * 90);
    // Internal probe notes stay in the JSON, not on the page.
    assert.doesNotMatch(html, /credentials: HTTP 503/);
});

test('en page and the refresh fragment', () => {
    const html = renderPage(sum, 'en');
    assert.match(html, /Some systems degraded/);
    assert.match(html, /href="\?lang=zh"/);
    const part = renderMain(sum, 'en');
    assert.doesNotMatch(part, /<html/);
    assert.match(part, /Remote access relay/);
});

test('names are escaped', () => {
    const evil = summarize({
        services: [{ id: 'x', name: { en: '<b>x</b>', zh: '<b>x</b>' }, checks: [] }],
        runs: [{ svc: 'x', state: OK, ts: now, checks: [] }],
        days: [],
        incidents: [],
        now,
    });
    assert.doesNotMatch(renderMain(evil, 'en'), /<b>x<\/b>/);
});
