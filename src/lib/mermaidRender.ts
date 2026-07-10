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
