// Captures the Electron renderer (served as the web UI by a headless
// alma-server) in the states the native e2e captures, as the 1:1 reference.
// Usage: node reference.mjs <serverURL> <outDir>
import http from 'node:http';
import fs from 'node:fs';
import { createRequire } from 'node:module';
import path from 'node:path';

// Playwright is global on the test machines (NODE_PATH), which ESM ignores.
const { chromium } = createRequire(import.meta.url)(path.join((process.env.NODE_PATH || '').split(path.delimiter)[0], 'playwright'));

const [base, out] = process.argv.slice(2);
fs.mkdirSync(out, { recursive: true });

const reply = 'Hello from **native** Alma. Here is a list:\n\n1. one\n2. two\n\n```go\nfmt.Println("hi")\n```\n\n- alpha\n- beta\n';
const llm = http.createServer((req, res) => {
    let body = '';
    req.on('data', c => (body += c));
    req.on('end', async () => {
        if (req.url.endsWith('/models')) return res.end('{"object":"list","data":[{"id":"fake-1","object":"model"}]}');
        const stream = JSON.parse(body || '{}').stream;
        if (!stream) {
            res.setHeader('Content-Type', 'application/json');
            return res.end(JSON.stringify({ id: 'x', object: 'chat.completion', created: 1, model: 'fake-1', choices: [{ index: 0, message: { role: 'assistant', content: 'Say hi' }, finish_reason: 'stop' }], usage: { prompt_tokens: 1, completion_tokens: 1, total_tokens: 2 } }));
        }
        res.setHeader('Content-Type', 'text/event-stream');
        const chunk = (content, finish) => res.write(`data: ${JSON.stringify({ id: 'x', object: 'chat.completion.chunk', created: 1, model: 'fake-1', choices: [{ index: 0, delta: { content }, finish_reason: finish ?? null }] })}\n\n`);
        for (const w of reply.split(/(?<= )/)) {
            chunk(w);
            await new Promise(r => setTimeout(r, Number(process.env.WORD_MS || 15)));
        }
        chunk('', 'stop');
        res.end('data: [DONE]\n\n');
    });
});
await new Promise(r => llm.listen(0, '127.0.0.1', r));
const llmURL = `http://127.0.0.1:${llm.address().port}/v1`;

const post = (p, b, m = 'POST') => fetch(base + p, { method: m, headers: { 'content-type': 'application/json' }, body: JSON.stringify(b) }).then(r => r.json());
await post('/api/providers', { id: 'fake', name: 'Fake', type: 'custom', apiKey: 'x', baseURL: llmURL, enabled: true, models: ['fake-1'], apiFormat: 'openai-chat' });
await post('/api/settings', { chat: { defaultModel: 'fake:fake-1' }, onboarding: { dismissed: true, permissionsDismissed: true } }, 'PUT');


// Every visible element's box and the styles that decide how it looks.
const dump = async (page, name) => {
    const items = await page.evaluate(() => {
        const out = [];
        const keep = ['fontFamily','fontSize','fontWeight','lineHeight','letterSpacing','color','backgroundColor','borderRadius','borderTopWidth','borderTopColor','borderBottomWidth','borderLeftWidth','boxShadow','paddingTop','paddingRight','paddingBottom','paddingLeft','opacity','backdropFilter'];
        for (const el of document.querySelectorAll('body *')) {
            const r = el.getBoundingClientRect();
            if (r.width < 1 || r.height < 1 || r.bottom < 0 || r.top > innerHeight || r.right < 0 || r.left > innerWidth) continue;
            const cs = getComputedStyle(el);
            if (cs.visibility === 'hidden' || cs.display === 'none' || Number(cs.opacity) === 0) continue;
            const text = [...el.childNodes].filter(n => n.nodeType === 3).map(n => n.textContent.trim()).join(' ').trim();
            const styled = cs.backgroundColor !== 'rgba(0, 0, 0, 0)' || cs.borderTopWidth !== '0px' || cs.boxShadow !== 'none' || cs.backgroundImage !== 'none';
            const tag = el.tagName.toLowerCase();
            if (!text && !styled && !['svg','img','textarea','input','button'].includes(tag)) continue;
            if (el.closest('svg') && tag !== 'svg') continue;
            const st = {};
            for (const k of keep) st[k] = cs[k];
            out.push({ tag, cls: (el.getAttribute('class') || '').slice(0, 160), text: text.slice(0, 80), x: Math.round(r.left*10)/10, y: Math.round(r.top*10)/10, w: Math.round(r.width*10)/10, h: Math.round(r.height*10)/10, svg: tag === 'svg' ? el.outerHTML.slice(0, 1500) : undefined, src: tag === 'img' ? el.getAttribute('src')?.slice(0, 200) : undefined, placeholder: el.getAttribute('placeholder') || undefined, st });
        }
        return out;
    });
    fs.writeFileSync(`${out}/${name}.json`, JSON.stringify(items, null, 1));
};

const browser = await chromium.launch();
for (const scheme of ['light', 'dark']) {
    const ctx = await browser.newContext({ viewport: { width: 1280, height: 820 }, deviceScaleFactor: 2, colorScheme: scheme });
    // The macOS desktop chrome, not the browser client's.
    await ctx.addInitScript(() => {
        const p = { get: async () => 'darwin' };
        Object.defineProperty(window, 'platform', { get: () => p, set: () => {}, configurable: true });
    });
    await ctx.grantPermissions(['clipboard-read', 'clipboard-write']);
    const page = await ctx.newPage();
    page.on('pageerror', e => console.log('pageerror', e.message));
    await page.goto(base + '/');
    await page.waitForTimeout(2500);
    // Dismiss onboarding / what's-new style overlays if any.
    await page.keyboard.press('Escape').catch(() => {});
    await page.waitForTimeout(500);
    const shot = async name => { await page.screenshot({ path: `${out}/${scheme}-${name}.png` }); await dump(page, `${scheme}-${name}`); console.log('shot', scheme, name); };
    await shot('1-home');
    if (scheme === 'dark') { await ctx.close(); continue; }
    const box = page.locator('textarea, [contenteditable="true"]').first();
    await box.click();
    await box.fill('Say hi');
    await shot('1b-typed');
    await page.keyboard.press('Enter');
    await page.waitForTimeout(250);
    await shot('2-streaming');
    await page.getByText('fmt.Println', { exact: false }).first().waitFor({ timeout: 30000 });
    await page.waitForTimeout(2500);
    await page.mouse.move(10, 400);
    await shot('3-done');
    // Hover the assistant message to show its actions.
    await page.getByText('Here is a list', { exact: false }).first().hover();
    await page.waitForTimeout(400);
    await shot('3b-hover');
    // Sidebar row context menu.
    const row = page.getByText('Say hi', { exact: true }).first();
    await row.click({ button: 'right' }).catch(e => console.log('ctx', e.message));
    await page.waitForTimeout(400);
    await shot('5-thread-menu');
    await page.keyboard.press('Escape');
    await page.waitForTimeout(300);
    // Animation frames: the animations (CSS animations and transitions)
    // under sel, paused at each time in ms after they began.
    const waitAnims = sel => page.evaluate(sel => new Promise(res => {
        const t0 = performance.now();
        const tick = () => {
            const as = document.getAnimations().filter(a => a.effect?.target?.closest?.(sel));
            if (as.length || performance.now() - t0 > 2000) { as.forEach(a => a.pause()); res(as.length); } else requestAnimationFrame(tick);
        };
        tick();
    }), sel);
    const frames = async (name, sel, times) => {
        console.log('anims', name, await waitAnims(sel));
        for (const t of times) {
            await page.evaluate(([sel, t]) => document.getAnimations().filter(a => a.effect?.target?.closest?.(sel)).forEach(a => { a.pause(); a.currentTime = t; }), [sel, t]);
            await shot(`${name}-${t}`);
        }
        await page.evaluate(sel => document.getAnimations().filter(a => a.effect?.target?.closest?.(sel)).forEach(a => a.play()), sel);
        await page.waitForTimeout(600);
    };
    const menuSel = '[data-radix-popper-content-wrapper]';
    await row.click({ button: 'right' });
    await frames('5a-menu-in', menuSel, [50, 100]);
    await page.keyboard.press('Escape');
    await frames('5b-menu-out', menuSel, [50, 100]);
    // A sonner toast: Copy thread ID's toast.success.
    await row.click({ button: 'right' });
    await page.waitForTimeout(400);
    await page.getByText('Copy thread ID', { exact: false }).first().click();
    await frames('5c-toast-in', '[data-sonner-toaster]', [100, 200]);
    await page.waitForTimeout(5000);
    const tryShot = async (name, fn) => {
        try { await fn(); await page.waitForTimeout(500); await shot(name); } catch (e) { console.log('skip', name, e.message); }
        await page.keyboard.press('Escape').catch(() => {});
        await page.mouse.click(700, 60).catch(() => {});
        await page.waitForTimeout(300);
    };
    await tryShot('6-model-menu', async () => {
        await page.locator('button:visible').filter({ has: page.locator('span', { hasText: /^fake-1$/ }) }).first().click({ timeout: 3000 });
        await frames('6a-model-in', '[data-radix-popper-content-wrapper]', [50, 100]);
    });
    // The CommandPalette: the searchThreads keybinding (Cmd+F on macOS).
    // Its 200ms opacity/scale/translate entrance, at rest, then a query.
    await page.mouse.move(700, 60);
    await tryShot('7-search', async () => {
        await page.keyboard.press('Meta+f');
        await frames('7a-search-in', '[class*="z-[200]"]', [50, 100]);
    });
    await tryShot('7b-search-query', async () => {
        await page.keyboard.press('Meta+f');
        await page.waitForTimeout(400);
        await page.keyboard.type('Say');
        await page.waitForTimeout(1200);
    });
    await tryShot('7c-search-arrow', async () => {
        await page.keyboard.press('Meta+f');
        await page.waitForTimeout(400);
        await page.keyboard.press('ArrowDown');
        await page.keyboard.press('ArrowDown');
        await page.waitForTimeout(300);
    });
    await tryShot('8-more-menu', async () => {
        await page.locator('button:visible').filter({ has: page.locator('svg.lucide-ellipsis') }).first().click({ timeout: 3000 });
        await frames('8a-more-in', '[data-radix-popper-content-wrapper]', [50, 100]);
    });
    await tryShot('9-message-menu', async () => {
        await page.getByText('Here is a list', { exact: false }).first().hover();
        await page.waitForTimeout(300);
        await page.locator('button:visible').filter({ has: page.locator('svg.lucide-ellipsis') }).last().click({ timeout: 3000 });
        await frames('9a-msg-menu', '.message-menu', [100, 200]);
    });
    // Dump the DOM text + key computed styles for exact values.
    fs.writeFileSync(`${out}/dom.html`, await page.content());
    // The Settings window (980×740, #/settings in the web build): every tab
    // at rest, by clicking its nav button.
    {
        const sp = await ctx.newPage();
        await sp.setViewportSize({ width: 980, height: 740 });
        await sp.goto(base + '/#/settings');
        await sp.waitForTimeout(2500);
        const sshot = async name => { await sp.screenshot({ path: `${out}/${scheme}-${name}.png` }); await dump(sp, `${scheme}-${name}`); console.log('shot', scheme, name); };
        await sshot('s-general');
        const navs = await sp.locator('.settings-shell button.w-full.flex.items-center.gap-3').allInnerTexts();
        fs.writeFileSync(`${out}/${scheme}-s-tabs.json`, JSON.stringify(navs));
        for (let i = 0; i < navs.length; i++) {
            try {
                await sp.locator('.settings-shell button.w-full.flex.items-center.gap-3').nth(i).click({ timeout: 3000 });
                await sp.waitForTimeout(1200);
                await sshot(`s-${String(i).padStart(2, '0')}`);
            } catch (e) { console.log('skip settings tab', i, e.message); }
        }
        // Search filter and hover.
        await sp.locator('.settings-shell button.w-full.flex.items-center.gap-3').first().click();
        await sp.waitForTimeout(800);
        await sp.locator('.settings-shell button.w-full.flex.items-center.gap-3').nth(2).hover();
        await sp.waitForTimeout(400);
        await sshot('s-hover');
        await sp.locator('.settings-shell input').first().fill('net');
        await sp.waitForTimeout(500);
        await sshot('s-search');
        await sp.close();
    }
    await ctx.close();
}
await browser.close();
llm.close();
