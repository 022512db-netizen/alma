/**
 * Shiki highlighter utility with debounced batch processing
 * Waits for a pause in new tasks before starting highlighting
 */
import { createHighlighter, type BundledLanguage, type BundledTheme, type Highlighter, type ThemeRegistration } from 'shiki';

// Common languages to preload
const PRELOAD_LANGUAGES: BundledLanguage[] = ['html', 'css', 'javascript', 'typescript', 'json', 'go', 'python', 'markdown', 'tsx', 'jsx', 'bash'];
const PRELOAD_THEMES: BundledTheme[] = ['one-dark-pro', 'one-light'];

// Cached highlighter instance
let highlighterPromise: Promise<Highlighter> | null = null;
let isHighlighterReady = false;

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
            isHighlighterReady = true;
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

interface HighlightTask {
    code: string;
    lang: string;
    theme: string;
    resolve: (html: string) => void;
    reject: (error: Error) => void;
}

// Queue for highlight tasks
const highlightQueue: HighlightTask[] = [];
let isProcessing = false;
let debounceTimer: ReturnType<typeof setTimeout> | null = null;

// Delay before starting highlighting after last task is added
// This allows the page to render first when many tasks come in at once
const DEBOUNCE_DELAY_MS = 500;

// Process queue one task at a time with idle callbacks
async function processQueue(): Promise<void> {
    if (isProcessing || highlightQueue.length === 0) return;

    isProcessing = true;

    while (highlightQueue.length > 0) {
        const task = highlightQueue.shift();
        if (!task) continue;

        try {
            const start = performance.now();
            if (!isHighlighterReady) {
                console.log('[Shiki] Waiting for highlighter to be ready...');
            }
            const highlighter = await getHighlighter();

            // Load language if not already loaded
            const loadedLangs = highlighter.getLoadedLanguages();
            if (!loadedLangs.includes(task.lang as BundledLanguage)) {
                try {
                    await highlighter.loadLanguage(task.lang as BundledLanguage);
                } catch {
                    // If language fails to load, use plaintext
                    task.lang = 'plaintext';
                }
            }

            // Check if theme is loaded
            const loadedThemes = highlighter.getLoadedThemes();
            let themeToUse = task.theme;
            if (!loadedThemes.includes(task.theme as BundledTheme)) {
                // Fall back to default theme
                console.warn(`[Shiki] Theme ${task.theme} not loaded, falling back to default`);
                themeToUse = task.theme.includes('light') ? 'one-light' : 'one-dark-pro';
            }

            console.log(`[Shiki] Starting codeToHtml for ${task.lang} (${task.code.length} chars)...`);
            const codeToHtmlStart = performance.now();
            const html = highlighter.codeToHtml(task.code, {
                lang: task.lang as BundledLanguage,
                theme: themeToUse as BundledTheme,
            });
            const codeToHtmlDuration = performance.now() - codeToHtmlStart;
            const totalDuration = performance.now() - start;
            if (totalDuration > 50) {
                console.warn(
                    `[Shiki] Highlight: codeToHtml=${codeToHtmlDuration.toFixed(0)}ms, total=${totalDuration.toFixed(0)}ms for ${task.lang} (${task.code.length} chars)`
                );
            }
            task.resolve(html);
        } catch (error) {
            task.reject(error as Error);
        }

        // Yield to main thread between tasks - use longer delay to let UI breathe
        if (highlightQueue.length > 0) {
            await new Promise<void>(resolve => {
                // Use setTimeout with reasonable delay to let UI breathe
                setTimeout(resolve, 100);
            });
        }
    }

    isProcessing = false;
}

// Schedule processing with debounce
function scheduleProcessing(): void {
    // Clear any existing timer
    if (debounceTimer) {
        clearTimeout(debounceTimer);
    }

    // Set new timer - processing will start after DEBOUNCE_DELAY_MS of no new tasks
    debounceTimer = setTimeout(() => {
        debounceTimer = null;
        processQueue();
    }, DEBOUNCE_DELAY_MS);
}

/**
 * Queue a highlight operation
 * Operations are debounced to allow page rendering before highlighting starts
 */
export function queueHighlight(code: string, lang: string, theme: string): Promise<string> {
    return new Promise((resolve, reject) => {
        highlightQueue.push({ code, lang, theme, resolve, reject });
        scheduleProcessing();
    });
}

/**
 * Highlight code with delayed execution (non-blocking)
 * Returns a promise that resolves with highlighted HTML
 */
export function highlightCode(code: string, lang: string, isDark: boolean): Promise<string> {
    const theme = isDark ? currentDarkTheme : currentLightTheme;
    return queueHighlight(code, lang, theme);
}

/**
 * Highlight code immediately without debounce (for streaming scenarios)
 * Use this when you need real-time highlighting during content generation
 */
export async function highlightCodeImmediate(code: string, lang: string, isDark: boolean): Promise<string> {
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

    return highlighter.codeToHtml(code, {
        lang: langToUse as BundledLanguage,
        theme: themeToUse as BundledTheme,
    });
}
