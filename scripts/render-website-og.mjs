#!/usr/bin/env node
// Renders alma.now's share images (Open Graph / X cards) from the site's own
// look: the grey canvas, the Slabo headline and the desktop screenshot, as
// the hero draws them. Run it after the hero or the screenshots change:
//
//   node scripts/render-website-og.mjs   (needs Playwright's Chromium)
//
// Writes website/assets/og-alma.png and og-alma-zh.png, 1200x630.
import { chromium } from 'playwright';
import { execFileSync } from 'node:child_process';
import { readFileSync, rmSync } from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

const root = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..');
const assets = path.join(root, 'website/assets');
const dataURL = (file, type) => `data:${type};base64,${readFileSync(path.join(assets, file)).toString('base64')}`;

const LANGS = {
    en: { out: 'og-alma.png', title: 'A powerful harness of its own,<br /><em>and the best herdr GUI.</em>' },
    zh: { out: 'og-alma-zh.png', title: '本身就是强大的 harness，<br /><em>也是最好用的 herdr 客户端。</em>' },
};

const page = ({ title }) => `<!doctype html>
<html><head><meta charset="utf-8" /><style>
@font-face { font-family: 'Slabo 27px'; src: url(${dataURL('Slabo27px-Regular.ttf', 'font/ttf')}); }
* { box-sizing: border-box; margin: 0; }
html, body { width: 1200px; height: 630px; overflow: hidden; }
body { background: #f4f4f6; color: #1c1c21; text-align: center; -webkit-font-smoothing: antialiased; }
.icon { display: block; width: 56px; height: 56px; margin: 46px auto 22px; border-radius: 13px; }
h1 { font: 400 58px/1.08 'Slabo 27px', 'Songti SC', 'STSong', serif; letter-spacing: -0.015em; }
h1 em { font-style: normal; color: #85858d; }
.shot { position: absolute; left: 100px; top: 322px; width: 1000px; border-radius: 12px; outline: 1px solid #e3e3e8; outline-offset: -1px; }
</style></head><body>
<img class="icon" src="${dataURL('alma.png', 'image/png')}" alt="" />
<h1>${title}</h1>
<img class="shot" src="${dataURL('site/desk-herdr-light.webp', 'image/webp')}" alt="" />
</body></html>`;

const browser = await chromium.launch();
const tab = await browser.newPage({ viewport: { width: 1200, height: 630 }, deviceScaleFactor: 2 });
for (const lang of Object.values(LANGS)) {
    await tab.setContent(page(lang), { waitUntil: 'load' });
    await tab.evaluate(() => document.fonts.ready);
    const big = path.join(assets, `.${lang.out}`);
    const out = path.join(assets, lang.out);
    await tab.screenshot({ path: big });
    // Drawn at 2x and brought down, so the screenshot's small text stays clean.
    execFileSync('sips', ['-z', '630', '1200', big, '--out', out], { stdio: 'ignore' });
    rmSync(big);
    console.log(`wrote ${path.relative(root, out)}`);
}
await browser.close();
