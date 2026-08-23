import { renderMermaidSVG, type RenderOptions } from 'beautiful-mermaid';

/**
 * Shared beautiful-mermaid rendering used by both the artifact-panel renderer
 * (MermaidRenderer) and the inline chat block (MermaidBlock). Keeping this in one
 * place means the theming and the Google-Fonts sanitization can never drift apart.
 */

export const MERMAID_DIAGRAM_FONT = '-apple-system, BlinkMacSystemFont, "Segoe UI", Roboto, "Helvetica Neue", Arial, sans-serif';

// Theme via Alma's own CSS custom properties. Because the generated SVG references
// `var(--background)` / `var(--foreground)` etc. directly, the diagram re-colors
// instantly on light/dark switch with no re-render — the tokens cascade into the
// injected SVG from Alma's :root / .dark scopes.
const BEAUTIFUL_OPTIONS: RenderOptions = {
    bg: 'var(--background)',
    fg: 'var(--foreground)',
    accent: 'var(--primary)',
    border: 'var(--border)',
    muted: 'var(--muted-foreground)',
    transparent: true,
    padding: 24,
};

// beautiful-mermaid hard-codes a Google Fonts `@import` into every SVG (default
// family "Inter"). Alma is an offline-capable desktop app — we don't want a network
// fetch per diagram, nor a webfont that clashes with the app's system font. Strip the
// external imports and pin the diagram text to Alma's own stack.
export function sanitizeBeautifulSvg(svg: string): string {
    return svg
        .replace(/\s*@import url\('https:\/\/fonts\.googleapis\.com[^']*'\);/g, '')
        .replace(/font-family:\s*'[^']*',\s*system-ui,\s*sans-serif;/g, `font-family: ${MERMAID_DIAGRAM_FONT};`);
}

// The CSS custom properties BEAUTIFUL_OPTIONS references. A standalone SVG (loaded
// into an <img> for rasterization) can't see Alma's :root/.dark scopes, so these must
// be resolved to concrete values and inlined before export.
const THEME_VARS = ['--background', '--foreground', '--primary', '--border', '--muted-foreground'];

/**
 * Rasterize a beautiful-mermaid SVG string to a PNG data URL, for the annotate-to-edit
 * flow (the lightbox annotator works on bitmaps). Theme vars are resolved from
 * `themeSource` (or the document root) and inlined; the app background is painted
 * behind the diagram so annotation strokes stay readable on the transparent SVG.
 */
export async function rasterizeMermaidSvg(svg: string, themeSource?: Element | null): Promise<string | null> {
    try {
        const root = new DOMParser().parseFromString(svg, 'image/svg+xml').documentElement;
        if (root.nodeName !== 'svg') return null;

        const computed = getComputedStyle(themeSource ?? document.documentElement);
        for (const name of THEME_VARS) {
            const value = computed.getPropertyValue(name).trim();
            if (value) (root as unknown as SVGSVGElement).style.setProperty(name, value);
        }

        const viewBox = root
            .getAttribute('viewBox')
            ?.split(/[\s,]+/)
            .map(Number);
        const width = parseFloat(root.getAttribute('width') || '') || viewBox?.[2] || 0;
        const height = parseFloat(root.getAttribute('height') || '') || viewBox?.[3] || 0;
        if (!width || !height) return null;

        const xml = new XMLSerializer().serializeToString(root);
        const url = URL.createObjectURL(new Blob([xml], { type: 'image/svg+xml;charset=utf-8' }));
        try {
            const img = await new Promise<HTMLImageElement>((resolve, reject) => {
                const el = new Image();
                el.onload = () => resolve(el);
                el.onerror = () => reject(new Error('SVG rasterization failed'));
                el.src = url;
            });
            // 2x for crisp text; cap the long edge so a giant diagram can't blow up canvas memory.
            const scale = Math.min(2, 8192 / Math.max(width, height));
            const canvas = document.createElement('canvas');
            canvas.width = Math.max(1, Math.round(width * scale));
            canvas.height = Math.max(1, Math.round(height * scale));
            const ctx = canvas.getContext('2d');
            if (!ctx) return null;
            ctx.fillStyle = computed.getPropertyValue('--background').trim() || '#ffffff';
            ctx.fillRect(0, 0, canvas.width, canvas.height);
            ctx.drawImage(img, 0, 0, canvas.width, canvas.height);
            return canvas.toDataURL('image/png');
        } finally {
            URL.revokeObjectURL(url);
        }
    } catch {
        return null;
    }
}

/**
 * Render mermaid source to a themed, sanitized SVG string via beautiful-mermaid.
 * Returns null when the diagram type is unsupported (pie/gantt/mindmap/…) or the
 * source is still incomplete (mid-stream) — callers should fall back to showing the
 * raw code (and, in the panel, to classic mermaid).
 */
export function renderBeautifulMermaid(code: string): string | null {
    try {
        const svg = renderMermaidSVG(code, BEAUTIFUL_OPTIONS);
        if (svg && svg.includes('<svg')) {
            return sanitizeBeautifulSvg(svg);
        }
        return null;
    } catch {
        return null;
    }
}

/**
 * Render a STILL-STREAMING mermaid source. Prefers dropping the trailing
 * partial line: a label mid-token ("B{Che") re-layouts the node on every delta,
 * so waiting for the newline yields exactly one clean morph per completed
 * statement instead of a churn of width changes. Falls back to the raw partial
 * source (the parser is lenient), and to null when nothing parses yet.
 */
export function renderStreamingMermaid(code: string): string | null {
    const nl = code.lastIndexOf('\n');
    if (nl > 0 && code.slice(nl + 1).trim() !== '') {
        const trimmed = renderBeautifulMermaid(code.slice(0, nl));
        if (trimmed) return trimmed;
    }
    return renderBeautifulMermaid(code);
}
