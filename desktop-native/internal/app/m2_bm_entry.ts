import { renderMermaidSVG } from "./node_modules/beautiful-mermaid/src/index.ts"
// Alma origin src/lib/mermaidRender.ts (797048a0), verbatim.
const BEAUTIFUL_OPTIONS: any = { bg: "var(--background)", fg: "var(--foreground)", accent: "var(--primary)", border: "var(--border)", muted: "var(--muted-foreground)", transparent: true, padding: 24 }
function normalizeStyleColorFunctions(code: string): string {
    return code.replace(/^(\s*(?:classDef|style|linkStyle)\s.*)$/gm, line =>
        line.replace(/\b(rgba?|hsla?)\(([^()]*)\)/gi, (match, fn: string, args: string) => {
            if (!args.includes(",")) return match;
            const parts = args.split(",").map(part => part.trim());
            if (parts.length === 4) return `${fn}(${parts.slice(0, 3).join(" ")} / ${parts[3]})`;
            return `${fn}(${parts.join(" ")})`;
        })
    );
}
function parseOpaqueColor(value: string): [number, number, number] | null {
    const v = value.trim().toLowerCase();
    const hex = v.match(/^#([0-9a-f]{3,4}|[0-9a-f]{6}|[0-9a-f]{8})$/);
    if (hex) {
        let h = hex[1];
        if (h.length <= 4) h = [...h].map(c => c + c).join("");
        if (h.length === 8 && parseInt(h.slice(6, 8), 16) < 0x99) return null;
        return [0, 2, 4].map(i => parseInt(h.slice(i, i + 2), 16)) as [number, number, number];
    }
    const fn = v.match(/^(rgba?|hsla?)\(([^()]*)\)$/);
    if (!fn) return null;
    const [channels, alpha] = fn[2].split("/").map(part => part.trim());
    if (alpha !== undefined && (alpha.endsWith("%") ? parseFloat(alpha) / 100 : parseFloat(alpha)) < 0.6) return null;
    const nums = channels.split(/\s+/).map(parseFloat);
    if (nums.length < 3 || nums.some(Number.isNaN)) return null;
    if (fn[1].startsWith("rgb")) return [nums[0], nums[1], nums[2]];
    const [h, sat, l] = [nums[0], nums[1] / 100, nums[2] / 100];
    const a = sat * Math.min(l, 1 - l);
    const f = (n: number) => { const k = (n + h / 30) % 12; return 255 * (l - a * Math.max(-1, Math.min(k - 3, 9 - k, 1))); };
    return [f(0), f(8), f(4)];
}
function ensureReadableStyleText(code: string): string {
    return code.replace(/^(\s*(?:classDef|style)\s+\S+\s+)(.+?)(;?)\s*$/gm, (line, head: string, props: string, semi: string) => {
        if (/(^|[\s,])color\s*:/i.test(props)) return line;
        const fill = props.match(/(?:^|[\s,])fill\s*:\s*([^,;]+)/i);
        const rgb = fill && parseOpaqueColor(fill[1]);
        if (!rgb) return line;
        const [r, g, b] = rgb.map(c => { const x = c / 255; return x <= 0.03928 ? x / 12.92 : ((x + 0.055) / 1.055) ** 2.4; });
        const luminance = 0.2126 * r + 0.7152 * g + 0.0722 * b;
        return `${head}${props},color:${luminance > 0.18 ? "#1f2328" : "#f6f8fa"}${semi}`;
    });
}
function normalizeSubgraphIds(code: string): string {
    const seen = new Set<string>();
    let next = 0;
    return code.replace(/^(\s*)subgraph\s+(.+?)\s*$/gm, (line, indent: string, rest: string) => {
        const explicit = rest.match(/^([\w-]+)\s*\[/);
        const id = explicit ? explicit[1] : rest.replace(/\s+/g, "_").replace(/[^\w]/g, "");
        if (explicit || (id && !seen.has(id))) { seen.add(id); return line; }
        while (seen.has(`subgraph_${next}`)) next++;
        const fresh = `subgraph_${next++}`;
        seen.add(fresh);
        return `${indent}subgraph ${fresh}[${rest}]`;
    });
}
function renderBeautifulMermaid(code: string): string {
    try {
        const svg = renderMermaidSVG(normalizeSubgraphIds(ensureReadableStyleText(normalizeStyleColorFunctions(code))), BEAUTIFUL_OPTIONS);
        if (svg && svg.includes("<svg")) return svg;
    } catch {}
    return "";
}
function renderStreamingMermaid(code: string): string {
    const nl = code.lastIndexOf("\n");
    if (nl > 0 && code.slice(nl + 1).trim() !== "") {
        const trimmed = renderBeautifulMermaid(code.slice(0, nl));
        if (trimmed) return trimmed;
    }
    return renderBeautifulMermaid(code);
}
(globalThis as any).m2BmRender = (code: string, streaming: boolean) => streaming ? renderStreamingMermaid(code) : renderBeautifulMermaid(code);
