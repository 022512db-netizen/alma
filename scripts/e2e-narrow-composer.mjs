/* global process */
// Checks that the new-chat composer shrinks with a narrow window instead of
// overflowing the content column (user report by email — the composer and
// its toolbar were cut off on the left edge of a narrow Windows window).
//
// Launches the BUILT app (`npx electron-vite build` first) with a throwaway
// userData + HOME and a mock OpenAI-compatible model with a long name, then for
// several window/sidebar widths checks that the composer form, its toolbar and
// the send button lie inside the page column, and saves a screenshot of each.
//
//   node scripts/e2e-narrow-composer.mjs [shotsDir]
// Needs `playwright` resolvable (NODE_PATH) and a GUI session (macOS).
import http from 'node:http';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import { createRequire } from 'node:module';

const require = createRequire(import.meta.url);
const { _electron } = require('playwright');

const shots = path.resolve(process.argv[2] || path.join(os.tmpdir(), 'alma-narrow-composer-shots'));
fs.mkdirSync(shots, { recursive: true });
const sandbox = fs.mkdtempSync(path.join(os.tmpdir(), 'alma-narrow-composer-'));
const userData = path.join(sandbox, 'userData');
const home = path.join(sandbox, 'home');
fs.mkdirSync(home, { recursive: true });

let failures = 0;
const check = (ok, label, extra = '') => {
    console.log(`${ok ? 'PASS' : 'FAIL'}  ${label}${extra ? `  — ${extra}` : ''}`);
    if (!ok) failures++;
};

const MODEL_ID = 'deepseek-v4.1-flash-with-a-rather-long-model-name';
const mock = http.createServer((req, res) => {
    res.writeHead(200, { 'content-type': 'application/json' });
    res.end(JSON.stringify({ object: 'list', data: [{ id: MODEL_ID, object: 'model' }] }));
});
await new Promise(r => mock.listen(0, '127.0.0.1', r));
const mockBase = `http://127.0.0.1:${mock.address().port}/v1`;

const app = await _electron.launch({
    args: ['.'],
    cwd: process.cwd(),
    env: { ...process.env, HOME: home, ALMA_USER_DATA_DIR: userData, NODE_ENV: 'production' },
    timeout: 120_000,
});
const port = await new Promise((resolve, reject) => {
    const timer = setTimeout(() => reject(new Error('API server port not logged')), 120_000);
    const onData = buf => {
        const m = /API server started on port (\d+)/.exec(buf.toString());
        if (m) {
            clearTimeout(timer);
            resolve(Number(m[1]));
        }
    };
    app.process().stdout.on('data', onData);
    app.process().stderr.on('data', onData);
});
const api = async (method, url, body) => {
    const res = await fetch(`http://127.0.0.1:${port}${url}`, {
        method,
        headers: { 'content-type': 'application/json' },
        body: body ? JSON.stringify(body) : undefined,
    });
    const text = await res.text();
    try {
        return JSON.parse(text);
    } catch {
        return text;
    }
};
const sleep = ms => new Promise(r => setTimeout(r, ms));

async function mainWindow() {
    for (let i = 0; i < 240; i++) {
        for (const w of app.windows()) {
            const url = w.url();
            if (!w.isClosed() && /index\.html|localhost:\d+\/?(#|$)/.test(url) && !/more-menu|appshot|quick-chat|settings|notifications/.test(url)) return w;
        }
        await sleep(500);
    }
    throw new Error('main window not found');
}

try {
    let page = await mainWindow();
    const provider = await api('POST', '/api/providers', {
        name: 'Mock',
        type: 'custom',
        apiKey: 'sk-mock',
        baseURL: mockBase,
        enabled: true,
        models: [
            {
                id: MODEL_ID,
                name: 'DeepSeek V4.1 Flash',
                isManual: true,
                capabilityOverrides: { functionCalling: true, reasoning: true, vision: true },
            },
        ],
    });
    // A named workspace, so the folder chip carries its label as in the report.
    const ws = await api('POST', '/api/workspaces', { path: home, name: 'Alma工作目录' });
    const current = await api('GET', '/api/settings');
    const theme = process.env.THEME || 'dark';
    await api('PUT', '/api/settings', {
        onboarding: { dismissed: true, permissionsDismissed: true },
        general: { ...current.general, theme, language: 'zh', defaultModel: `${provider.id}:${MODEL_ID}`, defaultWorkspaceId: ws.id },
        themeConfig: {
            ...current.themeConfig,
            ...(process.env.DARK_THEME ? { darkTheme: process.env.DARK_THEME } : {}),
            ...(process.env.LIGHT_THEME ? { lightTheme: process.env.LIGHT_THEME } : {}),
        },
    });
    // A retro theme recreates the main window (square corners): pick the live one.
    const wantTheme = theme === 'light' ? process.env.LIGHT_THEME : process.env.DARK_THEME;
    for (let i = 0; i < 60; i++) {
        await sleep(1000);
        page = await mainWindow();
        const got = await page.evaluate(() => document.documentElement.dataset.base46Theme).catch(() => null);
        if (got && (!wantTheme || got === wantTheme)) break;
    }
    await sleep(2000);
    page = await mainWindow();
    // Activity suggestions are one-line pills (whitespace-nowrap) under the
    // composer.
    await page.route('**/api/activity-recorder/suggestions**', route =>
        route.fulfill({
            contentType: 'application/json',
            body: JSON.stringify({
                suggestions: ['继续整理上周关于桌面端窄窗口下输入框布局问题的调查记录并给出修复方案', 'Summarize the notes', 'Draft a reply'],
            }),
        })
    );
    await page.reload();
    await page.evaluate(() => (location.hash = '#/'));
    const form = page.locator('form[data-slot="prompt-input"]').first();
    await form.waitFor({ timeout: 60_000 });
    await sleep(2500);

    // The main window's minimum is 800px and the sidebar's maximum 400px, so
    // 800/400 is the narrowest page a user can get.
    const cases = [
        { win: 1200, sidebar: 260 },
        { win: 1000, sidebar: 260 },
        { win: 800, sidebar: 260 },
        { win: 800, sidebar: 400 },
        // A composer left with a stale pixel width must still narrow.
        { win: 800, sidebar: 400, stale: true },
    ];
    const textarea = form.locator('textarea').first();
    for (const c of [...cases, ...cases.map(x => ({ ...x, text: true }))]) {
        await page.evaluate(stale => {
            const w = document.querySelector('form[data-slot="prompt-input"]').closest('.hero-fade');
            w.style.width = stale ? '700px' : '100%';
        }, !!c.stale);
        await textarea.fill(c.text ? 'A long single line typed into the composer without any spaces: ' + 'x'.repeat(160) : '');
        const s = await api('GET', '/api/settings');
        await api('PUT', '/api/settings', { ui: { ...s.ui, sidebarWidth: c.sidebar } });
        await app.evaluate(({ BrowserWindow }, w) => {
            for (const b of BrowserWindow.getAllWindows()) {
                if (!b.webContents.getURL().includes('index.html') || b.webContents.getURL().includes('#/more-menu')) continue;
                b.setSize(w, 760);
            }
        }, c.win);
        await sleep(1500);
        const m = await page.evaluate(() => {
            const f = document.querySelector('form[data-slot="prompt-input"]');
            const pageEl = f.closest('.overflow-y-auto');
            const tb = f.querySelector('.prompt-toolbar');
            const submit = f.querySelector('.prompt-submit-button');
            const r = el => {
                const b = el.getBoundingClientRect();
                return { left: Math.round(b.left), right: Math.round(b.right), width: Math.round(b.width) };
            };
            const tools = tb.firstElementChild;
            const col = f.closest('.max-w-2xl');
            const prevW = col.style.width;
            col.style.width = 'min-content';
            const colMinContent = Math.round(col.getBoundingClientRect().width);
            col.style.width = prevW;
            const chipEls = [...document.querySelectorAll('.suggestion-chip')];
            const chips = chipEls.map(r);
            const chipTextClipped = chipEls.some(b => {
                const t = (b.querySelector('span') || b).getBoundingClientRect();
                return t.left < b.getBoundingClientRect().left - 1;
            });
            return {
                page: r(pageEl),
                form: r(f),
                toolbar: r(tb),
                submit: r(submit),
                toolsClipped: tools.scrollWidth > tools.clientWidth + 1,
                visibleTools: [...tools.children].filter(ch => {
                    const b = ch.getBoundingClientRect();
                    return b.width > 0 && b.right <= tools.getBoundingClientRect().right + 1;
                }).length,
                totalTools: tools.children.length,
                chipsInside: chips.every(c => c.left >= r(pageEl).left && c.right <= r(pageEl).right),
                chipCount: chips.length,
                colMinContent,
                chipTextClipped,
                labels: [...f.querySelectorAll('[data-toolbar-label]')].filter(e => e.getBoundingClientRect().width > 0).map(e => e.dataset.toolbarLabel),
            };
        });
        const tag = `window ${c.win}px, sidebar ${c.sidebar}px${c.stale ? ', stale px width' : ''}${c.text ? ', long text' : ''}`;
        console.log(`  ${tag}: ${JSON.stringify(m)}`);
        check(
            m.form.left >= m.page.left && m.form.right <= m.page.right,
            `${tag}: composer inside the page column`,
            `page ${m.page.left}..${m.page.right}, form ${m.form.left}..${m.form.right}`
        );
        check(m.submit.right <= m.form.right && m.submit.left >= m.form.left, `${tag}: send button inside the composer`);
        check(
            m.chipCount > 0 && m.chipsInside && !m.chipTextClipped,
            `${tag}: suggestion pills inside the page column, text not cut on the left`,
            `${m.chipCount} pills`
        );
        check(!m.toolsClipped, `${tag}: no toolbar item cut off`, `${m.visibleTools}/${m.totalTools} items fit`);
        await page.screenshot({ path: path.join(shots, `composer-${c.win}-${c.sidebar}${c.stale ? '-stale' : ''}${c.text ? '-text' : ''}.png`) });
    }
} finally {
    await app.close().catch(() => {});
    mock.close();
}
console.log(failures ? `${failures} check(s) failed` : 'all checks passed');
process.exit(failures ? 1 : 0);
