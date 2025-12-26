/**
 * Shiki highlighter utility with debounced batch processing
 * Waits for a pause in new tasks before starting highlighting
 */
import { createHighlighter, type BundledLanguage, type BundledTheme, type Highlighter } from 'shiki';

// Common languages to preload
const PRELOAD_LANGUAGES: BundledLanguage[] = ['html', 'css', 'javascript', 'typescript', 'json', 'go', 'python', 'markdown', 'tsx', 'jsx'];
const PRELOAD_THEMES: BundledTheme[] = ['one-dark-pro', 'one-light'];

// Cached highlighter instance
let highlighterPromise: Promise<Highlighter> | null = null;
let isHighlighterReady = false;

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

interface HighlightTask {
    code: string;
    lang: string;
    theme: BundledTheme;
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

// Skip highlighting for code blocks larger than this to prevent UI freeze
// 518ms for 10353 chars is too slow - limit to ~3000 chars for ~150ms max
const MAX_CODE_SIZE_FOR_HIGHLIGHT = 5000;

// Process queue one task at a time with idle callbacks
async function processQueue(): Promise<void> {
    if (isProcessing || highlightQueue.length === 0) return;

    isProcessing = true;

    while (highlightQueue.length > 0) {
        const task = highlightQueue.shift();
        if (!task) continue;

        // Skip highlighting for very large code blocks to prevent UI freeze
        if (task.code.length > MAX_CODE_SIZE_FOR_HIGHLIGHT) {
            console.log(`[Shiki] Skipping highlight for large code (${task.code.length} chars > ${MAX_CODE_SIZE_FOR_HIGHLIGHT})`);
            const escapedCode = task.code.replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;');
            const lines = escapedCode
                .split('\n')
                .map(line => `<span class="line">${line}</span>`)
                .join('\n');
            task.resolve(`<pre class="shiki"><code>${lines}</code></pre>`);
            continue;
        }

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

            console.log(`[Shiki] Starting codeToHtml for ${task.lang} (${task.code.length} chars)...`);
            const codeToHtmlStart = performance.now();
            const html = highlighter.codeToHtml(task.code, {
                lang: task.lang as BundledLanguage,
                theme: task.theme,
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

        // Yield to main thread between tasks - use longer delay to prevent UI freeze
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
export function queueHighlight(code: string, lang: string, theme: BundledTheme): Promise<string> {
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
    const theme: BundledTheme = isDark ? 'one-dark-pro' : 'one-light';
    return queueHighlight(code, lang, theme);
}
