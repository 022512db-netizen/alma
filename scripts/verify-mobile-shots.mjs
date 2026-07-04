// Drive the mobile Alma bundle in Playwright WebKit (the iPhone's WKWebView
// engine) and screenshot the key screens. Local mode needs no backend.
//
// Usage: node scripts/verify-mobile-shots.mjs [baseUrl] [outDir]

import { webkit, devices } from 'playwright';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

const ROOT = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..');
const BASE = (process.argv[2] || 'http://127.0.0.1:8899/').replace(/\/?$/, '/');
const OUT = process.argv[3] || path.join(ROOT, '.verify-shots');

const iPhone = devices['iPhone 14 Pro'];
const browser = await webkit.launch();
const context = await browser.newContext({ ...iPhone });
// Present as a returning user so the cinematic intro doesn't cover the app —
// we want the everyday UI in the shots.
await context.addInitScript(() => {
    try {
        window.localStorage.setItem('alma.hasLaunchedBefore', 'true');
    } catch {
        /* ignore */
    }
});
const page = await context.newPage();

const errors = [];
page.on('pageerror', e => errors.push(e.message));

const shot = async (name, ms = 900) => {
    await page.waitForTimeout(ms);
    await page.screenshot({ path: path.join(OUT, `mobile-${name}.png`) });
    console.log(`  📸 mobile-${name}.png`);
};
const clickText = async (text, ms = 700) => {
    const el = page.getByText(text, { exact: false }).first();
    if (await el.count().catch(() => 0)) {
        await el.click({ timeout: 2000 }).catch(() => {});
        await page.waitForTimeout(ms);
        return true;
    }
    return false;
};

console.log(`[mobile] WebKit ${iPhone.viewport.width}x${iPhone.viewport.height} → ${BASE}`);
await page.goto(BASE, { waitUntil: 'domcontentloaded' });
await page.waitForTimeout(3800);
await shot('01-home');

// Open in-app Settings (HashRouter route; iOS defaults to the Connection tab).
await page.evaluate(() => {
    location.hash = '#/settings';
});
await page.waitForTimeout(1600);
await shot('02-settings-connection');

// Switch to Connected mode to reveal the relay pairing guidance.
(await clickText('Connected')) || (await clickText('Connect'));
await shot('03-connected-mode');

console.log(`\n[mobile] page errors: ${errors.length}`);
for (const e of errors.slice(0, 8)) console.log('   ✗', e);

await browser.close();
console.log(errors.length === 0 ? '[mobile] ✅ no page errors' : '[mobile] ⚠️ page errors above');
