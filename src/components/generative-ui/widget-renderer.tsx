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

import { useEffect, useRef, useState, useCallback, memo } from 'react';
import { Loader2 } from 'lucide-react';
import { assembleShellDocument, assembleDocument, LOADING_PHRASES } from './assemble-document';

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
    const [loaded, setLoaded] = useState(false);
    // Track whether we've initialized the shell (streaming mode)
    const shellInitRef = useRef(false);
    // Track last HTML sent to avoid redundant postMessages
    const lastSentHtmlRef = useRef('');
    // Debounce timer for streaming updates
    const debounceTimerRef = useRef<ReturnType<typeof setTimeout> | null>(null);
    // Track whether scripts have been run (only once, after streaming ends)
    const scriptsRunRef = useRef(false);
    // Track if we used streaming mode (shell document) for this render
    const usedStreamingRef = useRef(false);

    const isDark = typeof document !== 'undefined' && document.documentElement.classList.contains('dark');

    // ── Handle messages from iframe ──
    const handleMessage = useCallback((e: MessageEvent) => {
        if (!iframeRef.current) return;
        // Only handle messages from our iframe
        // Note: with sandbox="allow-scripts" (no allow-same-origin),
        // e.source comparison may not work. We rely on message type checking.
        const d = e.data;
        if (!d || typeof d !== 'object') return;

        if (d.type === 'widget-resize' && typeof d.height === 'number') {
            setHeight(Math.max(50, Math.min(d.height + 8, 4000)));
        }
        if (d.type === 'open-link' && typeof d.url === 'string') {
            window.systemFile?.openExternal(d.url).catch(err => {
                console.error('Failed to open external URL:', err);
            });
        }
    }, []);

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
            iframeRef.current.srcdoc = assembleShellDocument(isDark);
            setLoaded(false);
            setHeight(0);
        }
    }, [isStreaming, html, isDark]);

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
        iframeRef.current.srcdoc = assembleDocument(html, isDark);
        setLoaded(false);
        setHeight(0);
    }, [html, isStreaming, isDark]);

    // ── Fallback: force-show after 4s ──
    useEffect(() => {
        if (!html || (loaded && height > 0)) return;
        const timeout = setTimeout(() => {
            setLoaded(true);
            setHeight(h => (h > 0 ? h : 500));
        }, 4000);
        return () => clearTimeout(timeout);
    }, [html, loaded, height]);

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

    return (
        <div className="my-3 w-full max-w-2xl" data-testid="widget-renderer">
            {(title || description) && (
                <div className="mb-2 px-1">
                    {title && <h3 className="text-sm font-semibold text-foreground">{title}</h3>}
                    {description && <p className="text-xs text-muted-foreground">{description}</p>}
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
                    display: html ? undefined : 'none',
                }}
                title={title || 'Interactive widget'}
            />
        </div>
    );
});

WidgetRenderer.displayName = 'WidgetRenderer';
