// status.alma.now's HTML: rendered on the server from summarize()'s output,
// with a little script for local times, a probe from the visitor's own
// network, and a quiet refresh every minute.

import { OK, DEGRADED, DOWN } from './checks.mjs';

const T = {
    en: {
        title: 'Alma Status',
        brand: 'Status',
        headline: ['All systems operational', 'Some systems degraded', 'Some systems down'],
        collecting: 'Collecting data',
        stale: 'Checks paused',
        state: ['Operational', 'Degraded', 'Down'],
        noData: 'No data',
        updated: 'Updated',
        you: 'Your network',
        youChecking: 'Checking the relay from here…',
        youOk: 'Reaches the relay · {ms} ms',
        youFail: 'Can’t reach the relay from here',
        youFailHint: 'The relay itself is up, so the problem is likely the route from this network. Try another network or proxy.',
        daysAgo: '{n} days ago',
        today: 'Today',
        uptime: '{p} uptime',
        incidents: 'Past {n} days',
        noIncidents: 'No incidents.',
        ongoing: 'Ongoing',
        lasted: '{d}',
        forSoFar: 'for {d} so far',
        min: '{n} min',
        hour: '{n} h',
        day: '{n} d',
        dayDown: 'down {d}',
        dayDegraded: 'degraded {d}',
        dayOk: 'No incidents',
        other: '中文',
        otherLang: 'zh',
        locale: 'en',
    },
    zh: {
        title: 'Alma 服务状态',
        brand: '服务状态',
        headline: ['所有服务运行正常', '部分服务降级', '部分服务中断'],
        collecting: '正在收集数据',
        stale: '检测已暂停',
        state: ['正常', '降级', '中断'],
        noData: '暂无数据',
        updated: '更新于',
        you: '你的网络',
        youChecking: '正在从这里连接中继…',
        youOk: '能连上中继 · {ms} ms',
        youFail: '从这里连不上中继',
        youFailHint: '中继本身正常，多半是这个网络到中继的线路有问题，换个网络或代理试试。',
        daysAgo: '{n} 天前',
        today: '今天',
        uptime: '可用率 {p}',
        incidents: '最近 {n} 天',
        noIncidents: '没有故障。',
        ongoing: '进行中',
        lasted: '持续 {d}',
        forSoFar: '已持续 {d}',
        min: '{n} 分钟',
        hour: '{n} 小时',
        day: '{n} 天',
        dayDown: '中断 {d}',
        dayDegraded: '降级 {d}',
        dayOk: '无故障',
        other: 'English',
        otherLang: 'en',
        locale: 'zh-CN',
    },
};

export function pickLang(url, acceptLanguage) {
    const q = new URL(url).searchParams.get('lang');
    if (q === 'zh' || q === 'en') return q;
    return /^\s*zh\b/i.test(acceptLanguage || '') ? 'zh' : 'en';
}

const esc = s =>
    String(s).replace(/[&<>"']/g, c => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' })[c]);
const fill = (s, vars) => s.replace(/\{(\w+)\}/g, (_, k) => vars[k]);

export function duration(minutes, t) {
    const m = Math.max(1, Math.round(minutes));
    if (m < 60) return fill(t.min, { n: m });
    if (m < 48 * 60) {
        const h = Math.floor(m / 60);
        const r = m % 60;
        return fill(t.hour, { n: h }) + (r ? ' ' + fill(t.min, { n: r }) : '');
    }
    const d = Math.floor(m / 1440);
    const h = Math.floor((m % 1440) / 60);
    return fill(t.day, { n: d }) + (h ? ' ' + fill(t.hour, { n: h }) : '');
}

export function percent(x) {
    if (x == null) return '';
    if (x >= 1) return '100%';
    // Never round a bad stretch up to 100%.
    const p = Math.floor(x * 10_000) / 100;
    return `${p.toFixed(2)}%`;
}

const STATE_CLASS = ['ok', 'degraded', 'down'];

function time(ts, lang) {
    const iso = new Date(ts).toISOString();
    // Shown as UTC until the script turns it into the visitor's own time.
    return `<time datetime="${iso}" data-t="${ts}">${esc(iso.slice(0, 16).replace('T', ' '))} UTC</time>`;
}

function headline(sum, t) {
    if (sum.stale) return { cls: 'unknown', text: t.stale };
    if (sum.overall == null) return { cls: 'unknown', text: t.collecting };
    return { cls: STATE_CLASS[sum.overall], text: t.headline[sum.overall] };
}

function barTitle(b, t) {
    const parts = [b.day];
    if (b.state == null) parts.push(t.noData);
    else if (b.state === OK) parts.push(t.dayOk);
    else {
        if (b.downMin) parts.push(fill(t.dayDown, { d: duration(b.downMin, t) }));
        if (b.degradedMin) parts.push(fill(t.dayDegraded, { d: duration(b.degradedMin, t) }));
    }
    return parts.join(' · ');
}

function serviceRow(s, sum, t, lang) {
    const state = sum.stale || s.state == null ? null : s.state;
    const cls = state == null ? 'unknown' : STATE_CLASS[state];
    const word = state == null ? t.noData : t.state[state];
    const bars = s.bars
        .map(b => `<i class="${b.state == null ? 'none' : STATE_CLASS[b.state]}" title="${esc(barTitle(b, t))}"></i>`)
        .join('');
    return `<li class="svc" data-svc="${esc(s.id)}">
<div class="row"><span class="name">${esc(s.name[lang])}</span><span class="state ${cls}"><span class="dot"></span>${esc(word)}</span></div>
<div class="bars" aria-hidden="true">${bars}</div>
<div class="axis"><span><span class="d90">${esc(fill(t.daysAgo, { n: s.bars.length }))}</span><span class="d30">${esc(fill(t.daysAgo, { n: 30 }))}</span></span><span>${esc(s.uptime == null ? '' : fill(t.uptime, { p: percent(s.uptime) }))}</span><span>${esc(t.today)}</span></div>
</li>`;
}

function incidentRow(i, sum, t, lang) {
    const svc = sum.services.find(s => s.id === i.svc);
    const name = svc ? svc.name[lang] : i.svc;
    const how = i.end == null ? fill(t.forSoFar, { d: duration(i.minutes, t) }) : fill(t.lasted, { d: duration(i.minutes, t) });
    return `<li class="inc"><span class="state ${STATE_CLASS[i.state]}"><span class="dot"></span>${esc(t.state[i.state])}</span><span class="what">${esc(name)}</span><span class="when">${time(i.start, lang)} · ${esc(how)}${i.end == null ? ` · <b>${esc(t.ongoing)}</b>` : ''}</span></li>`;
}

/** The part of the page the refresh swaps in. */
export function renderMain(sum, lang) {
    const t = T[lang];
    const h = headline(sum, t);
    const relay = sum.services.find(s => s.id === 'relay');
    return `<section class="head ${h.cls}" data-relay="${relay?.state ?? ''}">
<h1><span class="dot"></span>${esc(h.text)}</h1>
${sum.checkedAt ? `<p class="updated">${esc(t.updated)} ${time(sum.checkedAt, lang)}</p>` : ''}
</section>
<section class="you" id="you" aria-live="polite"><span class="label">${esc(t.you)}</span><span class="result"><span class="state unknown"><span class="dot"></span></span><span class="text">${esc(t.youChecking)}</span></span><p class="hint" hidden></p></section>
<ul class="list">${sum.services.map(s => serviceRow(s, sum, t, lang)).join('\n')}</ul>
<section class="incidents">
<h2>${esc(fill(t.incidents, { n: 14 }))}</h2>
${sum.incidents.length ? `<ul>${sum.incidents.map(i => incidentRow(i, sum, t, lang)).join('')}</ul>` : `<p class="none">${esc(t.noIncidents)}</p>`}
</section>`;
}

export function renderPage(sum, lang) {
    const t = T[lang];
    const strings = {
        locale: t.locale,
        checking: t.youChecking,
        ok: t.youOk,
        fail: t.youFail,
        failHint: t.youFailHint,
    };
    return `<!doctype html>
<html lang="${t.locale}">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>${esc(t.title)}</title>
<meta name="description" content="${esc(t.title)}: relay, updates, website and accounts, checked every minute.">
<link rel="icon" href="https://alma.now/assets/alma-64.png">
<link rel="alternate" hreflang="en" href="https://status.alma.now/?lang=en">
<link rel="alternate" hreflang="zh-CN" href="https://status.alma.now/?lang=zh">
<meta name="theme-color" content="#f4f4f6" media="(prefers-color-scheme: light)">
<meta name="theme-color" content="#1a1a1e" media="(prefers-color-scheme: dark)">
<style>${CSS}</style>
</head>
<body>
<div class="wrap">
<header>
<a class="logo" href="https://alma.now/"><img src="https://alma.now/assets/alma-64.png" alt="" width="22" height="22"><span>Alma</span></a>
<span class="brand">${esc(t.brand)}</span>
<a class="lang" href="?lang=${t.otherLang}" hreflang="${t.otherLang === 'zh' ? 'zh-CN' : 'en'}">${esc(t.other)}</a>
</header>
<main id="main">
${renderMain(sum, lang)}
</main>
<footer><a href="https://alma.now/">alma.now</a><a href="https://discord.gg/h5brCvjVDM" rel="noopener">Discord</a><a href="/api/status">JSON</a></footer>
</div>
<script>window.__S=${JSON.stringify(strings).replace(/</g, '\\u003c')};window.__L=${JSON.stringify(lang)};</script>
<script>${SCRIPT}</script>
</body>
</html>`;
}

const CSS = `
:root{--bg:#f4f4f6;--fg:#1c1c21;--fg-2:#4b4b53;--muted:#85858d;--faint:#d6d6dc;--line:#e3e3e8;--card:#fff;
--ok:#2f9e5b;--degraded:#d98a1c;--down:#d1493f;--none:#e6e6eb;
--sans:-apple-system,BlinkMacSystemFont,'SF Pro Text','Inter','Segoe UI','PingFang SC','Hiragino Sans GB','Microsoft YaHei','Noto Sans SC',sans-serif;color-scheme:light}
@media (prefers-color-scheme:dark){:root{--bg:#1a1a1e;--fg:#ededf1;--fg-2:#b9b9c1;--muted:#8b8b94;--faint:#3a3a41;--line:#333339;--card:#232327;
--ok:#5ec486;--degraded:#f0b45a;--down:#ef6b62;--none:#2d2d33;color-scheme:dark}}
*{box-sizing:border-box}
html{-webkit-text-size-adjust:100%}
body{margin:0;background:var(--bg);color:var(--fg);font:15px/1.5 var(--sans);-webkit-font-smoothing:antialiased}
a{color:inherit}
.wrap{max-width:720px;margin:0 auto;padding:28px 20px 48px}
header{display:flex;align-items:center;gap:10px;margin-bottom:40px}
.logo{display:flex;align-items:center;gap:8px;text-decoration:none;font-weight:600}
.logo img{border-radius:5px}
.brand{color:var(--muted)}
.brand::before{content:'/';margin-right:10px;color:var(--faint)}
.lang{margin-left:auto;color:var(--muted);text-decoration:none;font-size:14px}
.lang:hover{color:var(--fg)}
.dot{display:inline-block;width:8px;height:8px;border-radius:50%;background:var(--muted);flex:none}
.ok .dot{background:var(--ok)}.degraded .dot{background:var(--degraded)}.down .dot{background:var(--down)}.unknown .dot{background:var(--faint)}
.head h1{display:flex;align-items:center;gap:12px;margin:0;font-size:24px;font-weight:600;letter-spacing:-.01em}
.head h1 .dot{width:10px;height:10px}
.updated{margin:6px 0 0 22px;color:var(--muted);font-size:13px}
.list{list-style:none;margin:28px 0 0;padding:0;border-top:1px solid var(--line)}
.svc{padding:18px 0 16px;border-bottom:1px solid var(--line)}
.row{display:flex;align-items:center;gap:12px}
.name{font-weight:500}
.state{display:inline-flex;align-items:center;gap:7px;margin-left:auto;color:var(--fg-2);font-size:14px;white-space:nowrap}
.state.degraded{color:var(--degraded)}.state.down{color:var(--down)}.state.unknown{color:var(--muted)}
.bars{display:flex;gap:2px;height:26px;margin-top:12px}
.bars i{flex:1;min-width:2px;border-radius:2px;background:var(--ok);opacity:.85}
.bars i.degraded{background:var(--degraded);opacity:1}.bars i.down{background:var(--down);opacity:1}.bars i.none{background:var(--none);opacity:1}
@media (hover:hover) and (pointer:fine){.bars i{transition:opacity .15s ease}.bars i:hover{opacity:.55}}
.axis{display:flex;justify-content:space-between;margin-top:6px;color:var(--muted);font-size:12px}
.d30{display:none}
@media (max-width:560px){.bars i:nth-child(-n+60){display:none}.d90{display:none}.d30{display:inline}}
.incidents{margin-top:36px}
.incidents h2{margin:0 0 10px;font-size:13px;font-weight:500;color:var(--muted)}
.incidents ul{list-style:none;margin:0;padding:0}
.inc{display:flex;flex-wrap:wrap;align-items:baseline;gap:4px 12px;padding:10px 0;border-bottom:1px solid var(--line);font-size:14px}
.inc .state{margin-left:0;min-width:56px}
.inc .when{margin-left:auto;color:var(--muted)}
.inc b{font-weight:500;color:var(--fg-2)}
.none{margin:0;color:var(--muted);font-size:14px}
.you{display:flex;flex-wrap:wrap;align-items:center;gap:6px 14px;margin-top:24px;padding:14px 16px;border:1px solid var(--line);border-radius:10px;background:var(--card);font-size:14px}
.you .label{color:var(--muted)}
.you .result{display:flex;align-items:center;gap:8px}
.you .state{margin:0}
.you .hint{flex-basis:100%;margin:0;color:var(--muted);font-size:13px}
footer{display:flex;gap:20px;margin-top:32px;font-size:13px}
footer a{color:var(--muted);text-decoration:none}
footer a:hover{color:var(--fg)}
`;

const SCRIPT = `(function(){
var S=window.__S,L=window.__L;
function localTimes(root){
  var f=new Intl.DateTimeFormat(S.locale,{month:'short',day:'numeric',hour:'2-digit',minute:'2-digit'});
  root.querySelectorAll('time[data-t]').forEach(function(el){el.textContent=f.format(new Date(+el.dataset.t));});
}
localTimes(document);
var you=document.getElementById('you'),dot=you.querySelector('.state'),text=you.querySelector('.text'),hint=you.querySelector('.hint');
function probe(){
  var c=new AbortController(),t0=performance.now(),timer=setTimeout(function(){c.abort();},8000);
  fetch('https://relay.alma.now/healthz?from=status',{cache:'no-store',signal:c.signal}).then(function(r){return r.json();}).then(function(j){
    clearTimeout(timer);if(!j||!j.ok)throw 0;
    dot.className='state ok';text.textContent=S.ok.replace('{ms}',Math.round(performance.now()-t0));hint.hidden=true;
  }).catch(function(){
    clearTimeout(timer);dot.className='state down';text.textContent=S.fail;
    var relay=document.querySelector('.head').dataset.relay;hint.textContent=S.failHint;hint.hidden=relay!=='0';
  });
}
probe();
setInterval(function(){
  if(document.hidden)return;
  fetch('/?part=main&lang='+L,{cache:'no-store'}).then(function(r){if(!r.ok)throw 0;return r.text();}).then(function(h){
    var m=document.getElementById('main');m.innerHTML=h;
    // Keep the live probe result instead of the fragment's 'checking…' row.
    m.querySelector('#you').replaceWith(you);localTimes(m);
  }).catch(function(){});
},60000);
})();`;
