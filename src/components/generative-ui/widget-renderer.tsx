/**
 * WidgetRenderer - Sandboxed iframe for AI-generated interactive HTML/SVG
 *
 * Streaming-aware rendering using morphdom for smooth incremental updates.
 * Reference: pi-generative-ui's shellHTML() + morphdom streaming pattern.
 *
 * Key design:
 * - iframe sandbox="allow-scripts" ONLY (no allow-same-origin)
 * - Shell HTML opens immediately with empty container + morphdom CDN
 * - Content updates sent via postMessage (not srcdoc replacement)
 * - morphdom diffs and patches only changed DOM nodes
 * - Scripts execute only after streaming completes via _runScripts()
 * - No syntax errors during streaming (HTML accumulated as string)
 */

import { useEffect, useRef, useState, useCallback, memo, useMemo } from 'react';
import { Loader2 } from 'lucide-react';
import { assembleShellDocument, assembleDocument, LOADING_PHRASES, WIDGET_THEME_VARS, type WidgetThemeSnapshot } from './assemble-document';
import { useArtifactWorkspaceContext } from '@/contexts/useArtifactWorkspaceContext';

export interface WidgetRendererProps {
    /** Short title for the visualization */
    title: string;
    /** One-sentence explanation of what this visualization demonstrates */
    description: string;
    /** Self-contained HTML fragment with inline <style> and <script> */
    html: string;
    /** Whether the html is still being streamed (partial content) */
    isStreaming?: boolean;
}

// Debounce interval for streaming updates (ms)
const STREAM_DEBOUNCE_MS = 150;
/** How long a widget may stay invisible before it is shown at a default size. */
const FORCE_SHOW_MS = 4000;

function useLoadingPhrase(active: boolean): string {
    const [index, setIndex] = useState(0);
    useEffect(() => {
        if (!active) return;
        setIndex(0);
        const interval = setInterval(() => {
            setIndex(i => (i + 1) % LOADING_PHRASES.length);
        }, 1800);
        return () => clearInterval(interval);
    }, [active]);
    return LOADING_PHRASES[index];
}

export const WidgetRenderer = memo(function WidgetRenderer({ title, description, html, isStreaming = false }: WidgetRendererProps) {
    const iframeRef = useRef<HTMLIFrameElement>(null);
    const [height, setHeight] = useState(0);
    const elementCountRef = useRef(0);
    const [elementCount, setElementCount] = useState(0);
    const [loaded, setLoaded] = useState(false);
    const shellInitRef = useRef(false);
    const lastSentHtmlRef = useRef('');
    const debounceTimerRef = useRef<ReturnType<typeof setTimeout> | null>(null);
    const scriptsRunRef = useRef(false);
    const usedStreamingRef = useRef(false);

    const isDark = typeof document !== 'undefined' && document.documentElement.classList.contains('dark');
    // Snapshot the host theme for the sandboxed document (no same-origin →
    // the host's CSS variables can't cascade in). Taken at render time; a
    // theme switch re-themes newly rendered widgets (rebuilding srcdoc on
    // live widgets would wipe their internal state).
    const widgetTheme = useMemo((): boolean | WidgetThemeSnapshot => {
        if (typeof document === 'undefined') return isDark;
        const root = document.documentElement;
        const computed = getComputedStyle(root);
        const cssVars: Record<string, string> = {};
        for (const key of WIDGET_THEME_VARS) {
            const value = computed.getPropertyValue(key).trim();
            if (value) cssVars[key] = value;
        }
        const themeName = root.getAttribute('data-base46-theme');
        const retroTheme = themeName === 'win98' || themeName === 'winxp' || themeName === 'longhorn' ? themeName : undefined;
        return { isDark, cssVars, win98: retroTheme === 'win98', retroTheme };
    }, [isDark]);

    // sendPrompt bridge: widget → chat message submission
    const { sendMessage } = useArtifactWorkspaceContext();

    // ── Handle messages from iframe ──
    const handleMessage = useCallback(
        (e: MessageEvent) => {
            if (!iframeRef.current) return;
            // Every widget on the page hears every other widget's messages.
            // Without this check a second widget's `widget-resize` gives THIS
            // one a height it never measured: `ready` flips true, the loading
            // state disappears, and what the reader gets is a correctly-sized
            // blank space where the HTML should be.
            if (e.source !== iframeRef.current.contentWindow) return;
            const d = e.data;
            if (!d || typeof d !== 'object') return;

            if (d.type === 'widget-resize' && typeof d.height === 'number') {
                setHeight(Math.max(50, Math.min(d.height + 8, 4000)));
                if (typeof d.elementCount === 'number') {
                    const prev = elementCountRef.current;
                    elementCountRef.current = d.elementCount;
                    // Notify React when element count changes during streaming
                    if (d.elementCount !== prev) {
                        setElementCount(d.elementCount);
                    }
                }
            }
            if (d.type === 'open-link' && typeof d.url === 'string') {
                window.systemFile?.openExternal(d.url).catch(err => {
                    console.error('Failed to open external URL:', err);
                });
            }
            if (d.type === 'send-prompt' && typeof d.text === 'string' && d.text.trim()) {
                sendMessage?.(d.text.trim());
            }
        },
        [sendMessage]
    );

    useEffect(() => {
        window.addEventListener('message', handleMessage);
        return () => window.removeEventListener('message', handleMessage);
    }, [handleMessage]);

    // ── Initialize shell document for streaming ──
    useEffect(() => {
        if (!iframeRef.current) return;

        if (isStreaming && html && !shellInitRef.current) {
            // First streaming update: load shell document
            shellInitRef.current = true;
            usedStreamingRef.current = true;
            scriptsRunRef.current = false;
            lastSentHtmlRef.current = '';
            iframeRef.current.srcdoc = assembleShellDocument(widgetTheme);
            setLoaded(false);
            setHeight(0);
        }
    }, [isStreaming, html, isDark, widgetTheme]);

    // ── Send streaming content updates via postMessage ──
    useEffect(() => {
        if (!html || !loaded || !iframeRef.current) return;

        if (usedStreamingRef.current && isStreaming) {
            // Streaming mode: debounced morphdom updates
            if (html === lastSentHtmlRef.current || html.length < 20) return;

            if (debounceTimerRef.current) return; // Already scheduled

            debounceTimerRef.current = setTimeout(() => {
                debounceTimerRef.current = null;
                if (!iframeRef.current || !html) return;
                lastSentHtmlRef.current = html;
                iframeRef.current.contentWindow?.postMessage({ type: 'set-content', html }, '*');
            }, STREAM_DEBOUNCE_MS);
        }
    }, [html, isStreaming, loaded]);

    // ── Streaming ended: send final content + run scripts ──
    useEffect(() => {
        if (!html || !loaded || !iframeRef.current) return;

        if (usedStreamingRef.current && !isStreaming && !scriptsRunRef.current) {
            // Streaming just ended: send final HTML and execute scripts
            if (debounceTimerRef.current) {
                clearTimeout(debounceTimerRef.current);
                debounceTimerRef.current = null;
            }
            scriptsRunRef.current = true;
            lastSentHtmlRef.current = html;
            iframeRef.current.contentWindow?.postMessage({ type: 'set-content', html }, '*');
            // Small delay to let morphdom finish, then run scripts
            setTimeout(() => {
                iframeRef.current?.contentWindow?.postMessage({ type: 'run-scripts' }, '*');
            }, 50);
        }
    }, [html, isStreaming, loaded]);

    // ── Non-streaming fallback: set full document directly ──
    useEffect(() => {
        if (!html || !iframeRef.current) return;
        if (usedStreamingRef.current) return; // Already using streaming mode
        if (isStreaming) return; // Wait for streaming to finish

        // Non-streaming: complete HTML available, set as full document
        shellInitRef.current = false;
        scriptsRunRef.current = true;
        iframeRef.current.srcdoc = assembleDocument(html, widgetTheme);
        setLoaded(false);
        setHeight(0);
    }, [html, isStreaming, isDark, widgetTheme]);

    // ── Fallback: force-show if no height ever arrives ──
    // Armed once, when the first HTML shows up, and NOT re-armed per delta.
    // With `html` in the dependency array the cleanup cancelled the pending
    // timer on every streamed chunk, so the one guarantee that the widget
    // becomes visible could never fire while content was still arriving —
    // the reader sat on "Sketching pixels…" indefinitely.
    const forceShowTimerRef = useRef<ReturnType<typeof setTimeout> | null>(null);
    useEffect(() => {
        if (!html || forceShowTimerRef.current) return;
        forceShowTimerRef.current = setTimeout(() => {
            forceShowTimerRef.current = null;
            // Re-checked at fire time: a widget that measured itself in the
            // meantime keeps its own height.
            setLoaded(true);
            setHeight(h => (h > 0 ? h : 500));
        }, FORCE_SHOW_MS);
    }, [html]);
    useEffect(
        () => () => {
            if (forceShowTimerRef.current) clearTimeout(forceShowTimerRef.current);
        },
        []
    );

    // ── Cleanup debounce timer ──
    useEffect(() => {
        return () => {
            if (debounceTimerRef.current) {
                clearTimeout(debounceTimerRef.current);
            }
        };
    }, []);

    const ready = loaded && height > 0;
    const showLoading = !!html && !ready && !isStreaming;
    const loadingPhrase = useLoadingPhrase(showLoading);

    // ── Shimmer: show only after element count stabilizes ──
    // New spatial elements → elementCount grows → reset timer.
    // Only after no new elements for 1.2s (data-only phase) show shimmer.
    const [layoutSettled, setLayoutSettled] = useState(false);
    const settleTimerRef = useRef<ReturnType<typeof setTimeout> | null>(null);
    const prevElementCountRef = useRef(0);

    useEffect(() => {
        if (!isStreaming || !ready) {
            setLayoutSettled(false);
            prevElementCountRef.current = 0;
            if (settleTimerRef.current) {
                clearTimeout(settleTimerRef.current);
                settleTimerRef.current = null;
            }
            return;
        }

        if (elementCount !== prevElementCountRef.current) {
            prevElementCountRef.current = elementCount;
            setLayoutSettled(false);
            if (settleTimerRef.current) {
                clearTimeout(settleTimerRef.current);
            }
            settleTimerRef.current = setTimeout(() => {
                settleTimerRef.current = null;
                setLayoutSettled(true);
            }, 1200);
        }

        return () => {
            if (settleTimerRef.current) {
                clearTimeout(settleTimerRef.current);
                settleTimerRef.current = null;
            }
        };
    }, [isStreaming, ready, elementCount]);

    const showShimmer = isStreaming && ready && layoutSettled;

    return (
        <div className="my-3 w-full" data-testid="widget-renderer">
            {(title || description) && (
                <div className="mb-5 px-1">
                    {title && <h3 className="text-base font-semibold text-foreground">{title}</h3>}
                    {description && <p className="mt-1.5 text-sm text-muted-foreground">{description}</p>}
                </div>
            )}

            {showLoading && (
                <div className="overflow-hidden rounded-xl border border-border/60 bg-muted/30">
                    <div className="h-0.5 animate-pulse bg-gradient-to-r from-primary/40 via-primary to-primary/40" />
                    <div className="flex items-center gap-3 px-4 py-3">
                        <Loader2 className="size-4 shrink-0 animate-spin text-muted-foreground" />
                        <span className="text-[13px] font-medium text-muted-foreground">{loadingPhrase}...</span>
                    </div>
                </div>
            )}

            <div className="relative" style={{ display: html ? undefined : 'none' }}>
                <iframe
                    ref={iframeRef}
                    sandbox="allow-scripts"
                    className="w-full"
                    onLoad={() => setLoaded(true)}
                    style={{
                        height: ready ? height : 0,
                        overflow: 'hidden',
                        background: 'transparent',
                        opacity: ready ? 1 : 0,
                        transition: 'opacity 300ms ease-in',
                    }}
                    title={title || 'Interactive widget'}
                />

                {/* Diagonal shimmer: light band sweeps from top-left to bottom-right */}
                <div
                    aria-hidden
                    className="pointer-events-none absolute inset-0 overflow-hidden rounded-xl"
                    style={{
                        opacity: showShimmer ? 1 : 0,
                        transition: 'opacity 600ms ease-out',
                        height: ready ? height : 0,
                    }}
                >
                    <div
                        className={showShimmer ? 'widget-shimmer-band' : undefined}
                        style={{
                            position: 'absolute',
                            // Oversized so the band can travel fully across the container
                            width: '200%',
                            height: '200%',
                            top: '-50%',
                            left: '-50%',
                            background: isDark
                                ? 'linear-gradient(135deg, transparent 40%, rgba(255,255,255,0.03) 45%, rgba(255,255,255,0.07) 50%, rgba(255,255,255,0.03) 55%, transparent 60%)'
                                : 'linear-gradient(135deg, transparent 40%, rgba(255,255,255,0.25) 45%, rgba(255,255,255,0.5) 50%, rgba(255,255,255,0.25) 55%, transparent 60%)',
                        }}
                    />
                </div>
            </div>
        </div>
    );
});

WidgetRenderer.displayName = 'WidgetRenderer';
