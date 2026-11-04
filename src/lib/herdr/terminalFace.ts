// The face a herdr pane's screen is drawn in: the family and size set for
// terminals in Settings → Terminal, as the built-in terminal draws them,
// then the Nerd Fonts on this computer for the glyphs agents and prompts
// use (powerline arrows, file icons), as herdr's own window falls back.

export const TERMINAL_FONT_FAMILY_DEFAULT = 'Menlo, Monaco, "Courier New", monospace';
export const TERMINAL_FONT_SIZE_DEFAULT = 13;

/** At most this many installed Nerd Fonts in the stack, as herdr's window takes. */
const NERD_FALLBACKS = 8;
/** Symbols-only Nerd Fonts, named in case they are installed under a name the list misses. */
const SYMBOLS = ['Symbols Nerd Font Mono', 'Symbols Nerd Font'];
const GENERIC = new Set(['monospace', 'ui-monospace', 'sans-serif', 'serif', 'system-ui', 'cursive', 'fantasy', 'emoji', 'math']);
const TAIL = ['ui-monospace', 'SFMono-Regular', 'Menlo', 'Consolas', '"Liberation Mono"', '"DejaVu Sans Mono"'];

const isNerd = (name: string) => /nerd font/i.test(name) || /\bNF[MP]?\b/.test(name);

/** The installed Nerd Fonts to fall back on, monospaced ones first. */
export function nerdFallbacks(installed: readonly string[]): string[] {
    const nerd = [...new Set(installed.filter(isNerd))];
    const mono = (n: string) => /\bmono\b|\bNFM\b/i.test(n);
    const symbols = (n: string) => /^symbols nerd font/i.test(n);
    nerd.sort((a, b) => Number(symbols(b)) - Number(symbols(a)) || Number(mono(b)) - Number(mono(a)) || a.localeCompare(b));
    return nerd.slice(0, NERD_FALLBACKS);
}

/** The families in a CSS `font-family` list, quotes taken off. */
function families(list: string): string[] {
    return list
        .split(',')
        .map(f => f.trim().replace(/^["']|["']$/g, ''))
        .filter(Boolean);
}

const quoted = (f: string) => (GENERIC.has(f) || /^[\w-]+$/.test(f) ? f : `"${f.replace(/"/g, '')}"`);

/** A `font-family` stack: the set family, Nerd Fonts, then monospace whatever is installed. */
export function terminalFontStack(setFamily: string | null | undefined, installed: readonly string[]): string {
    const set = families(setFamily?.trim() || TERMINAL_FONT_FAMILY_DEFAULT);
    const generic = set.filter(f => GENERIC.has(f));
    const named = set.filter(f => !GENERIC.has(f));
    const seen = new Set<string>();
    const out: string[] = [];
    const add = (f: string) => {
        const key = f.replace(/^["']|["']$/g, '').toLowerCase();
        if (seen.has(key)) return;
        seen.add(key);
        out.push(f.startsWith('"') ? f : quoted(f));
    };
    named.forEach(add);
    [...nerdFallbacks(installed), ...SYMBOLS].forEach(add);
    TAIL.forEach(add);
    generic.forEach(add);
    add('monospace');
    return out.join(', ');
}
