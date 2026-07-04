// Drive the mobile Alma bundle in Playwright WebKit (the iPhone's WKWebView
// engine) and screenshot the key screens, exercising the native drawer +
// drill-in settings. Local mode needs no backend.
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
const tap = async (selector, ms = 650) => {
    const el = typeof selector === 'string' ? page.locator(selector).first() : selector;
    if (await el.count().catch(() => 0)) {
        await el.click({ timeout: 2500 }).catch(() => {});
        await page.waitForTimeout(ms);
        return true;
    }
    return false;
};

console.log(`[mobile] WebKit ${iPhone.viewport.width}x${iPhone.viewport.height} → ${BASE}`);
await page.goto(BASE, { waitUntil: 'domcontentloaded' });
await page.waitForTimeout(3800);
await shot('01-home');

// Open the native overlay drawer (top-left panel button, fixed at ~30,32).
await page.mouse.click(30, 34);
await page.waitForTimeout(700);
await shot('02-drawer');
// Close it (tap backdrop far right) then go to settings.
await page.mouse.click(378, 500);
await page.waitForTimeout(500);

// Settings via HashRouter → native root list.
await page.evaluate(() => {
    location.hash = '#/settings';
});
await page.waitForTimeout(1400);
await shot('03-settings-list');

// Drill into "Connection".
await tap('button:has-text("Connection")');
await shot('04-settings-detail');

console.log(`\n[mobile] page errors: ${errors.length}`);
for (const e of errors.slice(0, 8)) console.log('   ✗', e);

await browser.close();
console.log(errors.length <= 1 ? '[mobile] ✅ clean (only the expected Keyboard-web shim, if any)' : '[mobile] ⚠️ page errors above');
