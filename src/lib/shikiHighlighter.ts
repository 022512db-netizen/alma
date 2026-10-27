/**
 * Shiki highlighter utility for syntax highlighting
 * With virtualized rendering, code blocks are highlighted directly without queuing
 */
import { createHighlighter, type BundledLanguage, type BundledTheme, type Highlighter, type ThemeInput, type ThemeRegistration } from 'shiki';
import { bundledThemes } from 'shiki/themes';

// Common languages to preload
const PRELOAD_LANGUAGES: BundledLanguage[] = ['html', 'css', 'javascript', 'typescript', 'json', 'go', 'python', 'markdown', 'tsx', 'jsx', 'bash'];

/**
 * The bundled One themes paint a markdown blockquote (`markup.quote.markdown`)
 * in their comment grey — #5c6370 on #282c34, #A0A1A7 italic on #FAFAFA —
 * about 2.3:1, and a ```markdown block that is all quote lines reads as a
 * faded smudge (Discord report, dark mode). In a code sample a quote is body
 * text, not a comment: give it the theme's editor foreground.
 */
function withReadableQuotes(theme: ThemeRegistration): ThemeRegistration {
    const foreground = theme.colors?.['editor.foreground'] ?? theme.fg;
    const tokenColors = (theme.tokenColors ?? []).map(rule => {
        const scopes = Array.isArray(rule.scope) ? rule.scope : rule.scope ? [rule.scope] : [];
        return scopes.some(sc => sc.startsWith('markup.quote')) ? { ...rule, settings: { foreground } } : rule;
    });
    return { ...theme, tokenColors };
}
const PRELOAD_THEMES: ThemeInput[] = (['one-dark-pro', 'one-light'] as const).map(name => () => bundledThemes[name]().then(m => withReadableQuotes(m.default)));

// Cached highlighter instance
let highlighterPromise: Promise<Highlighter> | null = null;

// Current active themes (custom base46 themes or built-in)
let currentDarkTheme: string = 'one-dark-pro';
let currentLightTheme: string = 'one-light';

// Track registered custom themes
const registeredThemes = new Set<string>();

/**
 * Get or create a cached highlighter with preloaded languages
 */
function getHighlighter(): Promise<Highlighter> {
    if (!highlighterPromise) {
        const start = performance.now();
        console.log('[Shiki] Starting highlighter initialization...');
        highlighterPromise = createHighlighter({
            themes: PRELOAD_THEMES,
            langs: PRELOAD_LANGUAGES,
        }).then(h => {
            console.log(`[Shiki] Highlighter ready in ${(performance.now() - start).toFixed(0)}ms`);
            return h;
        });
    }
    return highlighterPromise;
}

// Start preloading IMMEDIATELY when module loads (don't wait for idle)
if (typeof window !== 'undefined') {
    getHighlighter().catch(console.error);
}

/**
 * Register a custom theme with the highlighter
 */
export async function registerTheme(theme: ThemeRegistration): Promise<void> {
    const themeName = typeof theme.name === 'string' ? theme.name : 'custom-theme';

    // Skip if already registered
    if (registeredThemes.has(themeName)) {
        return;
    }

    const highlighter = await getHighlighter();
    await highlighter.loadTheme(theme);
    registeredThemes.add(themeName);
    console.log(`[Shiki] Registered custom theme: ${themeName}`);
}

/**
 * Set the active theme for dark mode
 */
export function setDarkTheme(themeName: string): void {
    currentDarkTheme = themeName;
    console.log(`[Shiki] Dark theme set to: ${themeName}`);
}

/**
 * Set the active theme for light mode
 */
export function setLightTheme(themeName: string): void {
    currentLightTheme = themeName;
    console.log(`[Shiki] Light theme set to: ${themeName}`);
}

/**
 * Reset themes to default
 */
export function resetThemes(): void {
    currentDarkTheme = 'one-dark-pro';
    currentLightTheme = 'one-light';
    console.log('[Shiki] Themes reset to defaults');
}

/**
 * Get current theme names
 */
export function getCurrentThemes(): { dark: string; light: string } {
    return {
        dark: currentDarkTheme,
        light: currentLightTheme,
    };
}

/**
 * Highlighted HTML by theme + lang + code, least recently used first.
 *
 * codeToHtml is synchronous and costs ~25ms per 100 lines. A code block that
 * scrolls out of the virtualized list and back, or a thread opened a second
 * time, used to pay that again for exactly the same input. Bounded by source
 * characters so a long session cannot grow it without limit.
 */
const HTML_CACHE_MAX_CHARS = 2_000_000;
const HTML_CACHE_MAX_ENTRY_CHARS = 200_000;
const htmlCache = new Map<string, string>();
const htmlCacheSizes = new Map<string, number>();
let htmlCacheChars = 0;

function rememberHtml(key: string, codeLength: number, html: string): void {
    if (codeLength > HTML_CACHE_MAX_ENTRY_CHARS) return;
    htmlCache.set(key, html);
    htmlCacheSizes.set(key, codeLength);
    htmlCacheChars += codeLength;
    for (const oldest of htmlCache.keys()) {
        if (htmlCacheChars <= HTML_CACHE_MAX_CHARS) break;
        htmlCacheChars -= htmlCacheSizes.get(oldest) ?? 0;
        htmlCache.delete(oldest);
        htmlCacheSizes.delete(oldest);
    }
}

/**
 * Highlight code directly
 * Returns a promise that resolves with highlighted HTML
 */
export async function highlightCode(code: string, lang: string, isDark: boolean): Promise<string> {
    const theme = isDark ? currentDarkTheme : currentLightTheme;
    const highlighter = await getHighlighter();

    // Load language if not already loaded
    const loadedLangs = highlighter.getLoadedLanguages();
    let langToUse = lang;
    if (!loadedLangs.includes(lang as BundledLanguage)) {
        try {
            await highlighter.loadLanguage(lang as BundledLanguage);
        } catch {
            langToUse = 'plaintext';
        }
    }

    // Check if theme is loaded
    const loadedThemes = highlighter.getLoadedThemes();
    let themeToUse = theme;
    if (!loadedThemes.includes(theme as BundledTheme)) {
        themeToUse = theme.includes('light') ? 'one-light' : 'one-dark-pro';
    }

    const cacheKey = `${themeToUse}\u0000${langToUse}\u0000${code}`;
    const cached = htmlCache.get(cacheKey);
    if (cached !== undefined) {
        // Refresh recency.
        htmlCache.delete(cacheKey);
        htmlCache.set(cacheKey, cached);
        return cached;
    }
    const html = highlighter.codeToHtml(code, {
        lang: langToUse as BundledLanguage,
        theme: themeToUse as BundledTheme,
    });
    rememberHtml(cacheKey, code.length, html);
    return html;
}

const escapeHtml = (text: string) => text.replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;');

/**
 * Highlight code and return one HTML fragment per source line (no <pre>/<code>
 * wrapper, no line wrapper). Views that lay lines out themselves — diffs,
 * gutters — inline each fragment where the plain text used to go, so shiki
 * colors the tokens while the view keeps owning the row.
 */
export async function highlightLines(code: string, lang: string, isDark: boolean): Promise<string[]> {
    const theme = isDark ? currentDarkTheme : currentLightTheme;
    const highlighter = await getHighlighter();

    let langToUse = lang;
    if (!highlighter.getLoadedLanguages().includes(lang as BundledLanguage)) {
        try {
            await highlighter.loadLanguage(lang as BundledLanguage);
        } catch {
            langToUse = 'plaintext';
        }
    }

    let themeToUse = theme;
    if (!highlighter.getLoadedThemes().includes(theme as BundledTheme)) {
        themeToUse = theme.includes('light') ? 'one-light' : 'one-dark-pro';
    }

    const { tokens } = highlighter.codeToTokens(code, {
        lang: langToUse as BundledLanguage,
        theme: themeToUse as BundledTheme,
    });
    return tokens.map(line =>
        line.map(token => (token.color ? `<span style="color:${token.color}">${escapeHtml(token.content)}</span>` : escapeHtml(token.content))).join('')
    );
}
