// G24: the decode/resize fixture. Run once on mac1, from the repo root:
//
//   npx tsx server-go/internal/activity/recorder/testdata/imagefix/record.mts [--gen | --gen-missing]
//
// --gen draws the frames (UI-like scenes, no real capture) and writes them
// as JPEGs; --gen-missing writes only the scenes that have no JPEG yet, so
// the committed ones keep their bytes; without either the committed JPEGs
// are read. Either way it records
// Node's own pipeline over them (the headless nativeImage: jpeg-js decode,
// Skia resize to CMP_SIZE; the recorder's hash, histogram, Hellinger
// distance, pixel diff and isDuplicate) to decisions.json, which
// image_fixture_test.go checks the Go port against.
import fs from 'node:fs';
import path from 'node:path';
import { createRequire } from 'node:module';
import { fileURLToPath } from 'node:url';
import { nativeImage } from '../../../../../../electron/headless/native-image.ts';

const dir = path.dirname(fileURLToPath(import.meta.url));
const CMP_SIZE = { width: 160, height: 90 };
const HIST_BINS = 32;
// DEFAULT_CONFIG's dedup thresholds.
const HIST_T = 0.05;
const PIXEL_T = 0.02;
const TOL = 30;

// ── activityRecorderService.ts, verbatim but for the types ──
function fnv1aGrayscaleHash(bitmap: Buffer): string {
    let hash = 0x811c9dc5;
    for (let i = 0; i < bitmap.length; i += 4) {
        const gray = (bitmap[i] * 77 + bitmap[i + 1] * 150 + bitmap[i + 2] * 29) >>> 8;
        hash ^= gray;
        hash = Math.imul(hash, 0x01000193);
    }
    return (hash >>> 0).toString(16).padStart(8, '0');
}
function computeGrayHistogram(bitmap: Buffer): number[] {
    const bins = new Array<number>(HIST_BINS).fill(0);
    let total = 0;
    for (let i = 0; i < bitmap.length; i += 4) {
        const gray = (bitmap[i] * 77 + bitmap[i + 1] * 150 + bitmap[i + 2] * 29) >>> 8;
        const bin = Math.min(HIST_BINS - 1, Math.floor((gray / 256) * HIST_BINS));
        bins[bin]++;
        total++;
    }
    if (total === 0) return bins;
    for (let i = 0; i < HIST_BINS; i++) bins[i] /= total;
    return bins;
}
function hellingerDistance(a: number[], b: number[]): number {
    if (a.length !== b.length) return 1;
    let acc = 0;
    for (let i = 0; i < a.length; i++) {
        const d = Math.sqrt(Math.max(0, a[i])) - Math.sqrt(Math.max(0, b[i]));
        acc += d * d;
    }
    return Math.sqrt(acc) / Math.SQRT2;
}
function pixelDiffFraction(a: Buffer, b: Buffer, tolerance: number): number {
    if (a.length !== b.length) return 1;
    let diff = 0;
    const total = a.length / 4;
    for (let i = 0; i < a.length; i += 4) {
        const dr = Math.abs(a[i] - b[i]);
        const dg = Math.abs(a[i + 1] - b[i + 1]);
        const db = Math.abs(a[i + 2] - b[i + 2]);
        if (dr > tolerance || dg > tolerance || db > tolerance) diff++;
    }
    return diff / total;
}

// ── The frames ──
type Ctx = any;
function rng(seed: number) {
    let s = seed >>> 0;
    return () => {
        s = (Math.imul(s, 1664525) + 1013904223) >>> 0;
        return s / 2 ** 32;
    };
}
const W = 1024;
const H = 640;

function words(ctx: Ctx, x0: number, y0: number, w: number, lines: number, seed: number, color: string, lh = 18) {
    const r = rng(seed);
    ctx.fillStyle = color;
    for (let l = 0; l < lines; l++) {
        let x = x0;
        const end = x0 + w * (0.55 + 0.45 * r());
        while (x < end) {
            const ww = 12 + Math.floor(r() * 48);
            ctx.fillRect(x, y0 + l * lh, Math.min(ww, end - x), 9);
            x += ww + 7;
        }
    }
}

function editor(ctx: Ctx, o: { dark?: boolean; scroll?: number; extraLine?: boolean; caret?: number; block?: number }) {
    const bg = o.dark ? '#1e1f22' : '#fbfbfa';
    const fg = o.dark ? '#c9ccd3' : '#2b2d31';
    ctx.fillStyle = bg;
    ctx.fillRect(0, 0, W, H);
    ctx.fillStyle = o.dark ? '#2b2d31' : '#eceef1';
    ctx.fillRect(0, 0, 220, H); // sidebar
    words(ctx, 18, 52, 180, 26, 7, o.dark ? '#8a8f98' : '#6b7079', 22);
    ctx.fillStyle = o.dark ? '#26282c' : '#e4e6ea';
    ctx.fillRect(0, 0, W, 34); // title bar
    ctx.fillStyle = '#ff5f57';
    ctx.fillRect(14, 12, 11, 11);
    ctx.fillStyle = '#febc2e';
    ctx.fillRect(32, 12, 11, 11);
    ctx.fillStyle = '#28c840';
    ctx.fillRect(50, 12, 11, 11);
    ctx.save();
    ctx.beginPath();
    ctx.rect(240, 48, W - 260, H - 64);
    ctx.clip();
    const s = o.scroll ?? 0;
    words(ctx, 260, 60 - s, W - 300, 34, 11, fg);
    words(ctx, 260, 60 - s, 120, 34, 12, '#3b82f6');
    if (o.extraLine) words(ctx, 260, 60 + 34 * 18, W - 300, 1, 99, fg);
    ctx.restore();
    if (o.caret !== undefined) {
        ctx.fillStyle = fg;
        ctx.fillRect(260 + o.caret, 60 + 9 * 18, 2, 14);
    }
    if (o.block) {
        // A contrasting panel of o.block thousandths of the screen.
        const area = (W * H * o.block) / 1000;
        const bw = Math.round(Math.sqrt(area * 1.6));
        const bh = Math.round(area / bw);
        ctx.fillStyle = '#d92d20';
        ctx.fillRect(W - bw - 40, H - bh - 40, bw, bh);
    }
}

function browser(ctx: Ctx, o: { frame?: number }) {
    ctx.fillStyle = '#ffffff';
    ctx.fillRect(0, 0, W, H);
    ctx.fillStyle = '#dee1e6';
    ctx.fillRect(0, 0, W, 72);
    ctx.fillStyle = '#ffffff';
    ctx.fillRect(120, 40, W - 240, 24);
    words(ctx, 130, 48, 300, 1, 3, '#5f6368');
    // The hero: a gradient, or a video's frame of noise over it.
    const g = ctx.createLinearGradient(60, 100, W - 60, 420);
    g.addColorStop(0, '#0f766e');
    g.addColorStop(1, '#f59e0b');
    ctx.fillStyle = g;
    ctx.fillRect(60, 100, W - 120, 320);
    if (o.frame !== undefined) {
        const r = rng(1000 + o.frame);
        for (let i = 0; i < 900; i++) {
            const c = Math.floor(r() * 255);
            ctx.fillStyle = `rgb(${c},${255 - c},${Math.floor(r() * 255)})`;
            ctx.fillRect(60 + Math.floor(r() * (W - 160)), 100 + Math.floor(r() * 280), 40, 40);
        }
    }
    words(ctx, 60, 450, W - 120, 8, 21, '#202124', 20);
}

const scenes: Record<string, (ctx: Ctx) => void> = {
    editor: ctx => editor(ctx, {}),
    editor_caret: ctx => editor(ctx, { caret: 140 }),
    editor_typed: ctx => editor(ctx, { extraLine: true }),
    editor_scroll: ctx => editor(ctx, { scroll: 18 }),
    editor_dark: ctx => editor(ctx, { dark: true }),
    // Panels around the 2% pixel threshold.
    editor_panel12: ctx => editor(ctx, { block: 12 }),
    // Panels whose histogram distance to editor sits at the 5% histogram
    // threshold (0.045-0.055) while their pixel diff stays under 2%: there
    // the threshold alone decides duplicate against changed.
    editor_panel13: ctx => editor(ctx, { block: 13 }),
    editor_panel14: ctx => editor(ctx, { block: 14 }),
    editor_panel15: ctx => editor(ctx, { block: 15 }),
    editor_panel18: ctx => editor(ctx, { block: 18 }),
    editor_panel22: ctx => editor(ctx, { block: 22 }),
    editor_panel30: ctx => editor(ctx, { block: 30 }),
    browser: ctx => browser(ctx, {}),
    browser_video1: ctx => browser(ctx, { frame: 1 }),
    browser_video2: ctx => browser(ctx, { frame: 2 }),
};

function gen(missingOnly: boolean) {
    const { createCanvas } = createRequire(import.meta.url)('@napi-rs/canvas');
    for (const [name, draw] of Object.entries(scenes)) {
        if (missingOnly && fs.existsSync(path.join(dir, `${name}.jpg`))) continue;
        const c = createCanvas(W, H);
        draw(c.getContext('2d'));
        // A full capture (jpegQuality 55) and the daemon's compare frame
        // (long edge 160, quality 0.4).
        fs.writeFileSync(path.join(dir, `${name}.jpg`), c.toBuffer('image/jpeg', 55));
        const s = createCanvas(160, 100);
        const sc = s.getContext('2d');
        sc.imageSmoothingQuality = 'high';
        sc.drawImage(c, 0, 0, 160, 100);
        fs.writeFileSync(path.join(dir, `${name}.cmp.jpg`), s.toBuffer('image/jpeg', 40));
    }
    // The same screen encoded again at another quality: other bytes.
    if (missingOnly && fs.existsSync(path.join(dir, 'editor_q80.jpg'))) return;
    const c = createCanvas(W, H);
    editor(c.getContext('2d'), {});
    fs.writeFileSync(path.join(dir, 'editor_q80.jpg'), c.toBuffer('image/jpeg', 80));
}

if (process.argv.includes('--gen')) gen(false);
else if (process.argv.includes('--gen-missing')) gen(true);

const frames: Record<string, { w: number; h: number; hash: string; hist: number[]; thumb: Buffer }> = {};
for (const f of fs.readdirSync(dir).filter(f => f.endsWith('.jpg')).sort()) {
    const img = nativeImage.createFromPath(path.join(dir, f));
    const { width, height } = img.getSize();
    const thumb = img.resize(CMP_SIZE).toBitmap();
    frames[f.replace(/\.jpg$/, '')] = { w: width, h: height, hash: fnv1aGrayscaleHash(thumb), hist: computeGrayHistogram(thumb), thumb };
}

const pairs: [string, string][] = [];
const add = (a: string, b: string) => {
    pairs.push([a, b]);
    if (frames[`${a}.cmp`] && frames[`${b}.cmp`]) pairs.push([`${a}.cmp`, `${b}.cmp`]);
    if (frames[`${b}.cmp`]) pairs.push([a, `${b}.cmp`]); // a full baseline, a compare frame
};
add('editor', 'editor');
add('editor', 'editor_q80');
for (const b of ['editor_caret', 'editor_typed', 'editor_scroll', 'editor_dark', 'editor_panel12', 'editor_panel13', 'editor_panel14', 'editor_panel15', 'editor_panel18', 'editor_panel22', 'editor_panel30', 'browser'])
    add('editor', b);
add('browser', 'browser_video1');
add('browser_video1', 'browser_video2');

const out = {
    note: 'Recorded by record.mts from Node (jpeg-js + Skia via @napi-rs/canvas); see image_fixture_test.go',
    node: process.version,
    thresholds: { histogramChangeThreshold: HIST_T, pixelDiffThreshold: PIXEL_T, pixelTolerance: TOL },
    frames: Object.fromEntries(Object.entries(frames).map(([k, v]) => [k, { w: v.w, h: v.h, hash: v.hash }])),
    pairs: pairs.map(([a, b]) => {
        const p = frames[a];
        const c = frames[b];
        const hDist = hellingerDistance(c.hist, p.hist);
        const pixDiff = pixelDiffFraction(c.thumb, p.thumb, TOL);
        // isDuplicate, with p as the baseline.
        let branch: string;
        let isDup: boolean;
        let diffPct: number;
        if (p.hash === c.hash) [branch, isDup, diffPct] = ['hash', true, 0];
        else if (hDist < HIST_T) [branch, isDup, diffPct] = ['pixel', pixDiff < PIXEL_T, pixDiff];
        else [branch, isDup, diffPct] = ['histogram', false, hDist];
        return { prev: a, cur: b, branch, isDup, diffPct, hDist, pixDiff };
    }),
};
fs.writeFileSync(path.join(dir, 'decisions.json'), JSON.stringify(out, null, 1) + '\n');
console.log(`${Object.keys(frames).length} frames, ${pairs.length} pairs`);
for (const p of out.pairs) console.log(`${p.prev} -> ${p.cur}: ${p.branch} dup=${p.isDup} diff=${p.diffPct.toFixed(4)} h=${p.hDist.toFixed(4)} px=${p.pixDiff.toFixed(4)}`);
