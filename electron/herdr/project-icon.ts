// A workspace's own logo, found in its folder: the card on the Agents
// screen shows it in place of the name's first letter.
//
// The folder is the git checkout its panes are in. Every image tracked
// there (git ls-files; a shallow walk where there is no git) is ranked by
// where it is and what it is called: an Xcode or Icon Composer app icon, an
// Electron/Tauri build icon, a logo, a favicon, a picture named after the
// project. Test data, vendored code and icon sets don't count. The best few
// are decoded and the wide ones (wordmarks) and the tiny ones sink; the
// winner comes back as a small square PNG.
//
// One look per folder serves every workspace in it and every client asking,
// kept a while so a sidebar asking every few minutes costs little.

import { execFile } from 'child_process';
import fs from 'fs';
import os from 'os';
import path from 'path';

/** The edge of the PNG sent: the card's mark is 22–24pt, so 3x and a bit. */
export const ICON_PX = 96;

const IMAGE = /\.(png|svg|ico|jpe?g|webp)$/i;

/** Folders whose images are never the project's own logo. */
const SKIP_DIR =
    /^(node_modules|vendor|vendors|third_party|third-party|thirdparty|deps|external|pods|carthage|\.git|\.next|\.nuxt|\.svelte-kit|\.turbo|\.cache|dist|out|target|coverage|deriveddata|tmp|temp|__fixtures__|fixtures?|testdata|test|tests|__tests__|e2e|spec|specs|__snapshots__|snapshots|mocks?|__mocks__|examples?|samples?|demos?|screenshots?|playground|benchmarks?|locales?|i18n|emoji|emojis|flags|avatars?|stickers?|wallpapers?|backgrounds?|textures?|sprites?|fonts?|node|site-packages|\.venv|venv)$/;

/** Folders that hold a project's own artwork. */
const ART_DIR = /^(public|static|assets|asset|build|buildresources|resources|res|app|images|image|img|imgs|media|branding|brand|logo|logos|icon|icons|art|artwork|\.github|docs|doc|web|www|site|src-tauri|electron)$/;

export interface IconCandidate {
    rel: string;
    score: number;
}

/** A name without its size or density suffixes: "icon-256@2x" → "icon". */
function stem(base: string): string {
    return base
        .toLowerCase()
        .replace(IMAGE, '')
        .replace(/@\dx$/, '')
        .replace(/[-_.]?(\d+x\d+|\d{2,4}(px)?|x?x?x?hdpi|mdpi|ldpi|dark|light|white|black|color|colour|mono|default|round|rounded|square|filled|transparent|bg|nobg|original|full|large|small)$/g, '')
        .replace(/[-_.]?(\d+x\d+|\d{2,4}(px)?|dark|light|white|black|color|colour|mono|default|round|rounded|square|filled|transparent)$/g, '');
}

/** How a project's name may be written in a file name. */
function nameForms(project: string): string[] {
    const p = project.toLowerCase();
    const forms = new Set([p, p.replace(/[-_ .]/g, ''), p.replace(/[-_ .]/g, '-'), p.replace(/[-_ .]/g, '_')]);
    return [...forms].filter(f => f.length >= 2);
}

/**
 * How likely a path (relative, `/`-separated) is the project's logo; null
 * when it can't be. `project` is the folder's name.
 */
export function rankIconPath(rel: string, project: string): number | null {
    if (!IMAGE.test(rel)) return null;
    const parts = rel.split('/');
    const file = parts[parts.length - 1];
    const dirs = parts.slice(0, -1).map(d => d.toLowerCase());
    if (dirs.some(d => SKIP_DIR.test(d) || d.startsWith('.') && d !== '.github')) return null;
    const ext = path.extname(file).toLowerCase();
    const s = stem(file);
    const names = nameForms(project);
    const inAppIconSet = dirs.some(d => d.endsWith('.appiconset'));
    const inIconComposer = dirs.some(d => d.endsWith('.icon'));
    const inMipmap = dirs.some(d => d.startsWith('mipmap'));
    // An icon set (lucide, flags, file types…) is many small pictures of
    // other things: inside an icons/ folder only the app's own names count.
    const inIconsDir = dirs.some(d => d === 'icons' || d === 'icon');

    let score: number;
    if (inAppIconSet) score = 92 + (/^(app)?icon/.test(s) ? 2 : 0) - (/(dark|tinted)/.test(file.toLowerCase()) ? 2 : 0);
    else if (inIconComposer) score = names.some(n => s.includes(n)) ? 90 : 84;
    else if (/^app[-_ ]?icon$/.test(s)) score = 90;
    else if (names.includes(s)) score = 86;
    else if (names.some(n => s === `${n}-icon` || s === `${n}_icon` || s === `${n}icon` || s === `${n}-logo` || s === `${n}_logo` || s === `${n}logo`)) score = 88;
    else if (s === 'logo' || /^logo[-_ ]?(mark|icon|symbol|square|only)$/.test(s) || /^(mark|symbol)$/.test(s)) score = 85;
    else if (s === 'icon' || s === 'app' || /^icon[-_ ]?(only|mark)$/.test(s)) score = 82;
    else if (inMipmap && /^ic_launcher$/.test(s)) score = 80;
    else if (s === 'favicon' || s === 'apple-touch-icon' || /^android-chrome$/.test(s)) score = 72;
    else if (/^logo[-_ ]/.test(s) && !/(text|word|type|full|horizontal|banner|wide|long|name|lockup)/.test(s)) score = 66;
    else if (names.some(n => s.startsWith(n)) && /(icon|logo)/.test(s)) score = 70;
    else if (/^ic_launcher_foreground$/.test(s)) score = 55;
    // A browser extension's or a web app's sizes: icons/128.png.
    else if (inIconsDir && /^(icon)?[-_]?$/.test(s) && /\d{2,4}/.test(file)) score = 82;
    else return null;

    if (inIconsDir && !inAppIconSet && score < 82 && !names.some(n => s.includes(n))) return null;

    // Near the top, or in a folder for artwork; a picture deep in a module
    // is more likely one of its own.
    const depth = dirs.length;
    score -= Math.max(0, depth - 1) * 3;
    if (depth === 0) score += 6;
    else if (ART_DIR.test(dirs[0]) || dirs.some(d => d === 'src-tauri' || d === 'build')) score += 4;
    // A folder named for the project's own app (ios/App/App/Assets.xcassets)
    // or the project, over a module's.
    if (dirs.some(d => names.includes(d))) score += 2;

    if (ext === '.svg') score += 2;
    else if (ext === '.ico') score -= 4;
    else if (ext === '.jpg' || ext === '.jpeg') score -= 8;
    // The bigger of a set of sizes (icon-1024 over icon-16).
    const size = /(\d{2,4})(?:x\d+)?(?:@(\d)x)?\.[a-z]+$/i.exec(file);
    if (size) {
        const px = Number(size[1]) * (size[2] ? Number(size[2]) : 1);
        score += px >= 512 ? 2 : px >= 128 ? 1 : px < 48 ? -3 : 0;
    }
    return score;
}

/** Runs git in a folder; null when it fails. */
function git(args: string[], cwd: string): Promise<string | null> {
    return new Promise(resolve => {
        execFile('git', args, { cwd, timeout: 10_000, maxBuffer: 64 * 1024 * 1024, env: { ...process.env, GIT_TERMINAL_PROMPT: '0', GIT_OPTIONAL_LOCKS: '0' } }, (err, stdout) =>
            resolve(err ? null : String(stdout))
        );
    });
}

/** The checkout a folder is in, else the folder itself (never home or /). */
export async function projectRoot(cwd: string): Promise<string | null> {
    const top = (await git(['rev-parse', '--show-toplevel'], cwd))?.trim();
    const root = path.resolve(top || cwd);
    const home = path.resolve(os.homedir());
    if (root === home || root === path.parse(root).root || home.startsWith(root + path.sep)) return null;
    return root;
}

/** The image files of a folder: git's, else a shallow walk. */
async function imageFiles(root: string): Promise<string[]> {
    const listed = await git(['ls-files', '-z', '--cached', '--others', '--exclude-standard', '--', '*.png', '*.svg', '*.ico', '*.jpg', '*.jpeg', '*.webp', '*.PNG', '*.SVG'], root);
    if (listed != null) return listed.split('\0').filter(Boolean);
    const out: string[] = [];
    const walk = (dir: string, rel: string, depth: number) => {
        if (out.length > 4000 || depth > 4) return;
        let entries: fs.Dirent[];
        try {
            entries = fs.readdirSync(dir, { withFileTypes: true });
        } catch {
            return;
        }
        for (const e of entries) {
            const r = rel ? `${rel}/${e.name}` : e.name;
            if (e.isDirectory()) {
                if (!SKIP_DIR.test(e.name.toLowerCase()) && !e.name.startsWith('.')) walk(path.join(dir, e.name), r, depth + 1);
            } else if (e.isFile() && IMAGE.test(e.name)) out.push(r);
        }
    };
    walk(root, '', 0);
    return out;
}

/** The paths most likely the logo, best first. */
export function rankIconPaths(files: string[], project: string, keep = 8): IconCandidate[] {
    const ranked: IconCandidate[] = [];
    for (const rel of files) {
        const score = rankIconPath(rel, project);
        if (score != null) ranked.push({ rel, score });
    }
    ranked.sort((a, b) => b.score - a.score || a.rel.length - b.rel.length);
    return ranked.slice(0, keep);
}

type CanvasLib = typeof import('@napi-rs/canvas');
let canvasLib: Promise<CanvasLib | null> | null = null;
function canvas(): Promise<CanvasLib | null> {
    // Loaded on first use: Skia costs an idle server ~35 MB.
    canvasLib ??= import('@napi-rs/canvas').catch(() => null);
    return canvasLib;
}

/** An .ico's largest PNG entry; null when it has none (Skia reads the rest). */
function icoPNG(b: Buffer): Buffer | null {
    if (b.length < 6 || b.readUInt16LE(0) !== 0 || b.readUInt16LE(2) !== 1) return null;
    let best: Buffer | null = null;
    let bestW = 0;
    for (let i = 0, n = b.readUInt16LE(4); i < n && 6 + 16 * (i + 1) <= b.length; i++) {
        const e = 6 + 16 * i;
        const w = b[e] || 256;
        const size = b.readUInt32LE(e + 8);
        const off = b.readUInt32LE(e + 12);
        if (off + size > b.length) continue;
        const d = b.subarray(off, off + size);
        if (w > bestW && d.subarray(0, 4).equals(Buffer.from([0x89, 0x50, 0x4e, 0x47]))) {
            best = d;
            bestW = w;
        }
    }
    return best;
}

interface Drawn {
    png: Buffer;
    score: number;
}

/** A candidate decoded and drawn into a square; its score moved by what it looks like. */
async function draw(root: string, c: IconCandidate): Promise<Drawn | null> {
    const lib = await canvas();
    if (!lib) return null;
    const file = path.join(root, c.rel);
    let bytes: Buffer;
    try {
        const st = fs.statSync(file);
        if (!st.isFile() || st.size === 0 || st.size > 8 * 1024 * 1024) return null;
        bytes = fs.readFileSync(file);
    } catch {
        return null;
    }
    if (c.rel.toLowerCase().endsWith('.ico')) bytes = icoPNG(bytes) ?? bytes;
    let img: Awaited<ReturnType<CanvasLib['loadImage']>>;
    try {
        img = await lib.loadImage(bytes);
    } catch {
        return null;
    }
    const w = img.width;
    const h = img.height;
    if (!w || !h) return null;
    let score = c.score;
    const aspect = Math.max(w, h) / Math.min(w, h);
    // A wordmark or a banner is no mark for a small square.
    if (aspect > 1.6) score -= 40;
    else if (aspect > 1.2) score -= 12;
    const isSvg = c.rel.toLowerCase().endsWith('.svg');
    if (!isSvg) {
        const edge = Math.min(w, h);
        if (edge < 32) score -= 14;
        else if (edge < 64) score -= 6;
        else if (edge >= 256) score += 2;
    }
    const out = lib.createCanvas(ICON_PX, ICON_PX);
    const ctx = out.getContext('2d');
    ctx.imageSmoothingEnabled = true;
    ctx.imageSmoothingQuality = 'high';
    const k = Math.min(ICON_PX / w, ICON_PX / h);
    const dw = w * k;
    const dh = h * k;
    ctx.drawImage(img, (ICON_PX - dw) / 2, (ICON_PX - dh) / 2, dw, dh);
    // Nothing drawn (an SVG Skia can't paint, a blank layer): not a logo.
    const px = ctx.getImageData(0, 0, ICON_PX, ICON_PX).data;
    let opaque = 0;
    for (let i = 3; i < px.length; i += 4) if (px[i] > 24) opaque++;
    if (opaque < (ICON_PX * ICON_PX) / 50) return null;
    // A black (or white) mark on nothing disappears on a card of the same
    // shade in one of the themes; a full app icon reads on both.
    const coverage = opaque / (ICON_PX * ICON_PX);
    if (coverage < 0.55) {
        let lum = 0;
        let spread = 0;
        const ls: number[] = [];
        for (let i = 0; i < px.length; i += 4) {
            if (px[i + 3] <= 24) continue;
            const l = (0.2126 * px[i] + 0.7152 * px[i + 1] + 0.0722 * px[i + 2]) / 255;
            ls.push(l);
            lum += l;
        }
        lum /= ls.length;
        for (const l of ls) spread += Math.abs(l - lum);
        spread /= ls.length;
        if ((lum < 0.18 || lum > 0.88) && spread < 0.12) score -= 10;
    }
    return { png: out.toBuffer('image/png'), score };
}

/** A folder's logo as a small PNG, and the file it came from; null for none. */
export async function findProjectIcon(root: string): Promise<{ png: Buffer; file: string } | null> {
    const files = await imageFiles(root);
    const ranked = rankIconPaths(files, path.basename(root));
    let best: (Drawn & { rel: string }) | null = null;
    for (const c of ranked) {
        // The rest can't beat the best even with every bonus.
        if (best && c.score + 2 < best.score) break;
        const d = await draw(root, c);
        if (d && (!best || d.score > best.score)) best = { ...d, rel: c.rel };
    }
    return best ? { png: best.png, file: best.rel } : null;
}

interface Kept {
    at: number;
    icon: Promise<{ png: Buffer; file: string } | null>;
}

const KEEP_MS = 10 * 60_000;

/** Every workspace's logo, one look per folder, kept KEEP_MS. */
export class HerdrProjectIcons {
    private byRoot = new Map<string, Kept>();
    private rootOf = new Map<string, { at: number; root: Promise<string | null> }>();

    constructor(private readonly find = findProjectIcon) {}

    private root(cwd: string): Promise<string | null> {
        const kept = this.rootOf.get(cwd);
        if (kept && Date.now() - kept.at < KEEP_MS) return kept.root;
        const root = projectRoot(cwd).catch(() => null);
        this.rootOf.set(cwd, { at: Date.now(), root });
        return root;
    }

    private icon(root: string): Kept['icon'] {
        const kept = this.byRoot.get(root);
        if (kept && Date.now() - kept.at < KEEP_MS) return kept.icon;
        const icon = this.find(root).catch(() => null);
        this.byRoot.set(root, { at: Date.now(), icon });
        return icon;
    }

    /**
     * Each workspace's logo as a data: URL, by workspace id. A workspace's
     * folder is the checkout most of its panes are in.
     */
    async forPanes(panes: { workspace: string; cwd: string }[]): Promise<Record<string, string>> {
        const roots = new Map<string, Map<string, number>>();
        await Promise.all(
            panes.map(async p => {
                const root = await this.root(p.cwd);
                if (!root) return;
                const counts = roots.get(p.workspace) ?? new Map<string, number>();
                counts.set(root, (counts.get(root) ?? 0) + 1);
                roots.set(p.workspace, counts);
            })
        );
        const out: Record<string, string> = {};
        await Promise.all(
            [...roots].map(async ([ws, counts]) => {
                const root = [...counts].sort((a, b) => b[1] - a[1] || a[0].length - b[0].length)[0]?.[0];
                const icon = root ? await this.icon(root) : null;
                if (icon) out[ws] = `data:image/png;base64,${icon.png.toString('base64')}`;
            })
        );
        return out;
    }
}
