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
 * beautiful-mermaid splits `classDef`/`style`/`linkStyle` properties on every
 * comma, so `fill:rgba(20,184,166,0.15)` became `fill:"rgba(20"` — an invalid
 * paint that SVG renders as solid black (and the theme's dark text on it is
 * invisible in light mode). Rewrite color functions on those lines to the
 * comma-free CSS syntax: `rgba(20 184 166 / 0.15)`, `hsl(25 95% 53%)`.
 */
export function normalizeStyleColorFunctions(code: string): string {
    return code.replace(/^(\s*(?:classDef|style|linkStyle)\s.*)$/gm, line =>
        line.replace(/\b(rgba?|hsla?)\(([^()]*)\)/gi, (match, fn: string, args: string) => {
            if (!args.includes(',')) return match;
            const parts = args.split(',').map(part => part.trim());
            if (parts.length === 4) return `${fn}(${parts.slice(0, 3).join(' ')} / ${parts[3]})`;
            return `${fn}(${parts.join(' ')})`;
        })
    );
}

function parseOpaqueColor(value: string): [number, number, number] | null {
    const v = value.trim().toLowerCase();
    const hex = v.match(/^#([0-9a-f]{3,4}|[0-9a-f]{6}|[0-9a-f]{8})$/);
    if (hex) {
        let h = hex[1];
        if (h.length <= 4) h = [...h].map(c => c + c).join('');
        if (h.length === 8 && parseInt(h.slice(6, 8), 16) < 0x99) return null;
        return [0, 2, 4].map(i => parseInt(h.slice(i, i + 2), 16)) as [number, number, number];
    }
    const fn = v.match(/^(rgba?|hsla?)\(([^()]*)\)$/);
    if (!fn) return null;
    const [channels, alpha] = fn[2].split('/').map(part => part.trim());
    if (alpha !== undefined && (alpha.endsWith('%') ? parseFloat(alpha) / 100 : parseFloat(alpha)) < 0.6) return null;
    const nums = channels.split(/\s+/).map(parseFloat);
    if (nums.length < 3 || nums.some(Number.isNaN)) return null;
    if (fn[1].startsWith('rgb')) return [nums[0], nums[1], nums[2]];
    const [h, sat, l] = [nums[0], nums[1] / 100, nums[2] / 100];
    const a = sat * Math.min(l, 1 - l);
    const f = (n: number) => {
        const k = (n + h / 30) % 12;
        return 255 * (l - a * Math.max(-1, Math.min(k - 3, 9 - k, 1)));
    };
    return [f(0), f(8), f(4)];
}

/**
 * A `fill` without a `color` keeps the theme's text color: dark text on an
 * author's dark fill in light mode, light text on a pastel fill in dark mode —
 * unreadable either way. Give opaque fills a contrasting text color; faint
 * (translucent) fills sit on the theme background, so theme text stays right.
 * Expects comma-free color functions (run after normalizeStyleColorFunctions).
 */
export function ensureReadableStyleText(code: string): string {
    return code.replace(/^(\s*(?:classDef|style)\s+\S+\s+)(.+?)(;?)\s*$/gm, (line, head: string, props: string, semi: string) => {
        if (/(^|[\s,])color\s*:/i.test(props)) return line;
        const fill = props.match(/(?:^|[\s,])fill\s*:\s*([^,;]+)/i);
        const rgb = fill && parseOpaqueColor(fill[1]);
        if (!rgb) return line;
        const [r, g, b] = rgb.map(c => {
            const x = c / 255;
            return x <= 0.03928 ? x / 12.92 : ((x + 0.055) / 1.055) ** 2.4;
        });
        const luminance = 0.2126 * r + 0.7152 * g + 0.0722 * b;
        return `${head}${props},color:${luminance > 0.18 ? '#1f2328' : '#f6f8fa'}${semi}`;
    });
}

/**
 * beautiful-mermaid derives a bare subgraph's id by dropping every non-`\w`
 * character, so `subgraph 前端` and `subgraph 后端` both got the id "" and the
 * second merged into the first (drawn twice as "前端", edges misrouted). Give
 * such subgraphs an explicit ASCII id, keeping the title as the label.
 */
export function normalizeSubgraphIds(code: string): string {
    const seen = new Set<string>();
    let next = 0;
    return code.replace(/^(\s*)subgraph\s+(.+?)\s*$/gm, (line, indent: string, rest: string) => {
        const explicit = rest.match(/^([\w-]+)\s*\[/);
        const id = explicit ? explicit[1] : rest.replace(/\s+/g, '_').replace(/[^\w]/g, '');
        if (explicit || (id && !seen.has(id))) {
            seen.add(id);
            return line;
        }
        while (seen.has(`subgraph_${next}`)) next++;
        const fresh = `subgraph_${next++}`;
        seen.add(fresh);
        return `${indent}subgraph ${fresh}[${rest}]`;
    });
}

/**
 * Render mermaid source to a themed, sanitized SVG string via beautiful-mermaid.
 * Returns null when the diagram type is unsupported (pie/gantt/mindmap/…) or the
 * source is still incomplete (mid-stream) — callers should fall back to showing the
 * raw code (and, in the panel, to classic mermaid).
 */
export function renderBeautifulMermaid(code: string): string | null {
    try {
        const svg = renderMermaidSVG(normalizeSubgraphIds(ensureReadableStyleText(normalizeStyleColorFunctions(code))), BEAUTIFUL_OPTIONS);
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
