/**
 * A website's icon, for using it as a project icon. Reads the page's
 * <link rel="icon" / "apple-touch-icon"> tags and its web manifest, tries the
 * largest first, then /favicon.ico, then Google's favicon service. The result
 * is a data URL so the project keeps the icon without the network.
 */
import { nativeImage } from './headless/electron-shim';

/** Stored icons are this many pixels square, like app icons (installed-apps.ts). */
const ICON_PX = 64;
const FETCH_TIMEOUT_MS = 8000;
const MAX_HTML_BYTES = 1024 * 1024;
const MAX_ICON_BYTES = 2 * 1024 * 1024;
const MAX_SVG_BYTES = 100 * 1024;
const UA = 'Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/130.0 Safari/537.36';

interface Candidate {
    url: string;
    /** Largest declared edge in px; 0 when unknown. SVG counts as scalable. */
    size: number;
    svg: boolean;
}

/** Accepts "example.com", "https://example.com/page", etc. Only http(s). */
export function normalizeSiteUrl(input: string): URL | null {
    const trimmed = input.trim();
    if (!trimmed) return null;
    const withScheme = /^[a-z][a-z0-9+.-]*:\/\//i.test(trimmed) ? trimmed : `https://${trimmed}`;
    try {
        const url = new URL(withScheme);
        if (url.protocol !== 'http:' && url.protocol !== 'https:') return null;
        if (!url.hostname.includes('.') && url.hostname !== 'localhost') return null;
        return url;
    } catch {
        // Not a URL at all.
        return null;
    }
}

async function fetchLimited(url: string, maxBytes: number): Promise<{ buf: Buffer; type: string; finalUrl: string } | null> {
    const ctrl = new AbortController();
    const timer = setTimeout(() => ctrl.abort(), FETCH_TIMEOUT_MS);
    try {
        const res = await fetch(url, { signal: ctrl.signal, redirect: 'follow', headers: { 'User-Agent': UA, Accept: '*/*' } });
        if (!res.ok || !res.body) return null;
        const chunks: Buffer[] = [];
        let total = 0;
        const reader = res.body.getReader();
        for (;;) {
            const { done, value } = await reader.read();
            if (done) break;
            total += value.byteLength;
            if (total > maxBytes) {
                await reader.cancel();
                return null;
            }
            chunks.push(Buffer.from(value));
        }
        return { buf: Buffer.concat(chunks), type: (res.headers.get('content-type') ?? '').toLowerCase(), finalUrl: res.url || url };
    } catch {
        // Network error or timeout: this source has no icon to give.
        return null;
    } finally {
        clearTimeout(timer);
    }
}

function attr(tag: string, name: string): string | null {
    const m = tag.match(new RegExp(`\\s${name}\\s*=\\s*(?:"([^"]*)"|'([^']*)'|([^\\s>]+))`, 'i'));
    return m ? (m[1] ?? m[2] ?? m[3] ?? '') : null;
}

function largestSize(sizes: string | null | undefined): number {
    if (!sizes) return 0;
    let best = 0;
    for (const token of sizes.split(/\s+/)) {
        const m = token.match(/^(\d+)x(\d+)$/i);
        if (m) best = Math.max(best, Math.min(Number(m[1]), Number(m[2])));
    }
    return best;
}

function resolve(href: string, base: string): string | null {
    try {
        const url = new URL(href, base);
        return url.protocol === 'http:' || url.protocol === 'https:' ? url.href : null;
    } catch {
        // Malformed href: skip it.
        return null;
    }
}

/** Icon links declared in the page head, plus the manifest link if any. */
export function parseIconLinks(html: string, base: string): { icons: Candidate[]; manifest: string | null } {
    const icons: Candidate[] = [];
    let manifest: string | null = null;
    for (const tag of html.match(/<link\b[^>]*>/gi) ?? []) {
        const rel = (attr(tag, 'rel') ?? '').toLowerCase().split(/\s+/);
        const href = attr(tag, 'href');
        if (!href) continue;
        const url = resolve(href, base);
        if (!url) continue;
        if (rel.includes('manifest')) {
            manifest ??= url;
            continue;
        }
        // mask-icon is a one-color silhouette meant for tinting, not a picture.
        if (rel.includes('mask-icon')) continue;
        const touch = rel.includes('apple-touch-icon') || rel.includes('apple-touch-icon-precomposed');
        if (!touch && !rel.includes('icon')) continue;
        const svg = (attr(tag, 'type') ?? '').includes('svg') || /\.svg(?:$|\?)/i.test(url);
        // Apple touch icons without sizes are 180px by convention.
        icons.push({ url, size: largestSize(attr(tag, 'sizes')) || (touch ? 180 : 0), svg });
    }
    return { icons, manifest };
}

function manifestIcons(json: string, base: string): Candidate[] {
    try {
        const data = JSON.parse(json) as { icons?: Array<{ src?: string; sizes?: string; type?: string; purpose?: string }> };
        const out: Candidate[] = [];
        for (const icon of data.icons ?? []) {
            if (!icon.src) continue;
            // Maskable icons are padded for the OS to crop; a plain one looks right as is.
            if (icon.purpose && !icon.purpose.split(/\s+/).includes('any')) continue;
            const url = resolve(icon.src, base);
            if (url) out.push({ url, size: largestSize(icon.sizes), svg: (icon.type ?? '').includes('svg') || /\.svg(?:$|\?)/i.test(url) });
        }
        return out;
    } catch {
        // Not JSON: the manifest adds nothing.
        return [];
    }
}

/** Largest first; a raster at least ICON_PX beats SVG (SVGs can't be resized here and may use CSS the img tag ignores). */
export function rankCandidates(list: Candidate[]): Candidate[] {
    const seen = new Set<string>();
    const unique = list.filter(c => !seen.has(c.url) && seen.add(c.url));
    const score = (c: Candidate) => (c.svg ? ICON_PX - 1 : c.size);
    return unique.sort((a, b) => score(b) - score(a));
}

function toDataUrl(buf: Buffer, type: string, url: string): { dataUrl: string; px: number } | null {
    const isSvg = type.includes('svg') || /\.svg(?:$|\?)/i.test(url) || buf.subarray(0, 256).toString('utf8').includes('<svg');
    if (isSvg) {
        if (buf.byteLength > MAX_SVG_BYTES) return null;
        return { dataUrl: `data:image/svg+xml;base64,${buf.toString('base64')}`, px: ICON_PX };
    }
    const image = nativeImage.createFromBuffer(buf);
    if (image.isEmpty()) return null;
    const { width, height } = image.getSize();
    const px = Math.min(width, height);
    if (px === 0) return null;
    const sized = px > ICON_PX ? image.resize({ width: ICON_PX, height: ICON_PX, quality: 'best' }) : image;
    return { dataUrl: sized.toDataURL(), px };
}

/** The best icon found for the site, as a data URL, or null when none could be read. */
export async function siteIcon(input: string): Promise<string | null> {
    const site = normalizeSiteUrl(input);
    if (!site) return null;

    const candidates: Candidate[] = [];
    const page = await fetchLimited(site.href, MAX_HTML_BYTES);
    const base = page?.finalUrl ?? site.href;
    if (page && page.type.includes('html')) {
        const { icons, manifest } = parseIconLinks(page.buf.toString('utf8'), base);
        candidates.push(...icons);
        if (manifest) {
            const m = await fetchLimited(manifest, MAX_HTML_BYTES);
            if (m) candidates.push(...manifestIcons(m.buf.toString('utf8'), manifest));
        }
    }
    const origin = new URL(base).origin;
    candidates.push({ url: `${origin}/favicon.ico`, size: 0, svg: false });

    // Keep a small icon only as a fallback: a larger source further down may still answer.
    let fallback: string | null = null;
    for (const c of rankCandidates(candidates).slice(0, 6)) {
        const got = await fetchLimited(c.url, MAX_ICON_BYTES);
        const icon = got && toDataUrl(got.buf, got.type, c.url);
        if (!icon) continue;
        if (icon.px >= 32) return icon.dataUrl;
        fallback ??= icon.dataUrl;
    }
    const google = await fetchLimited(`https://www.google.com/s2/favicons?domain=${encodeURIComponent(new URL(base).hostname)}&sz=128`, MAX_ICON_BYTES);
    const icon = google && toDataUrl(google.buf, google.type, '');
    if (icon && (icon.px >= 32 || !fallback)) return icon.dataUrl;
    return fallback;
}
