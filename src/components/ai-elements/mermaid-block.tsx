'use client';

import { memo, useState, useEffect, useRef, useContext, useCallback } from 'react';
import { Maximize2, ZoomIn, ZoomOut, RotateCcw, Copy, Check } from 'lucide-react';
import { cn } from '@/lib/utils';
import { useZoomPan } from '@/hooks';
import { writeTextToClipboard } from '@/lib/clipboard';
import { renderBeautifulMermaid } from '@/lib/mermaidRender';
import { ArtifactPanelContext } from '@/contexts/artifactPanelContextDef';
import type { Artifact } from '@/types/artifact';
import { AsyncCodeBlock } from './async-code-block';

interface MermaidBlockProps {
    code: string;
    className?: string;
    isStreaming?: boolean;
}

// Re-render ELK layout at most this often while the message is still streaming, so a
// long diagram being typed out doesn't run a full sync layout on every token delta.
const STREAMING_RENDER_DEBOUNCE_MS = 220;

const MIN_SCALE = 0.25;
const MAX_SCALE = 4;
const ZOOM_STEP = 0.25;

// Stable, collision-resistant id derived from the diagram source, so re-renders (and
// re-opens of the panel) reuse the same artifact tab instead of stacking duplicates.
function hashCode(str: string): string {
    let h = 5381;
    for (let i = 0; i < str.length; i++) {
        h = (h * 33) ^ str.charCodeAt(i);
    }
    return (h >>> 0).toString(36);
}

/**
 * Inline mermaid diagram inside an assistant message.
 *
 * - Renders synchronously via beautiful-mermaid (themed with Alma's CSS vars).
 * - Pan + zoom right in the chat (drag to pan, Ctrl/Cmd + wheel to zoom); the shared
 *   useZoomPan hook keeps this identical to the artifact panel.
 * - While streaming, the diagram source is usually incomplete → render throws → we
 *   show the raw code block until it parses, gating out mid-stream flicker.
 * - Unsupported diagram types (pie/gantt/mindmap/…) also render as null here; the code
 *   block stays, and "expand" opens the panel where classic mermaid can render.
 * - Click-to-expand opens the artifact panel when a panel context exists; it degrades
 *   gracefully to a plain inline diagram when it doesn't.
 */
export const MermaidBlock = memo(function MermaidBlock({ code, className, isStreaming = false }: MermaidBlockProps) {
    // Render synchronously on first mount for already-complete messages (the common
    // case: scrolling history / switching threads) so there's no code→diagram flash.
    // While streaming, start null and let the debounced effect fill it in.
    const [svg, setSvg] = useState<string | null>(() => (isStreaming ? null : renderBeautifulMermaid(code)));
    // Optional: the block may render in contexts without an ArtifactPanelProvider
    // (e.g. previews). useContext returns null there instead of throwing.
    const panel = useContext(ArtifactPanelContext);
    const debounceRef = useRef<ReturnType<typeof setTimeout> | null>(null);
    const { containerRef, scale, isDragging, isReset, transform, zoomIn, zoomOut, reset } = useZoomPan({
        minScale: MIN_SCALE,
        maxScale: MAX_SCALE,
        step: ZOOM_STEP,
    });

    useEffect(() => {
        const render = () => setSvg(renderBeautifulMermaid(code));

        if (isStreaming) {
            if (debounceRef.current) clearTimeout(debounceRef.current);
            debounceRef.current = setTimeout(render, STREAMING_RENDER_DEBOUNCE_MS);
            return () => {
                if (debounceRef.current) clearTimeout(debounceRef.current);
            };
        }

        // Not streaming: render immediately (also fires when streaming just ended).
        if (debounceRef.current) {
            clearTimeout(debounceRef.current);
            debounceRef.current = null;
        }
        render();
    }, [code, isStreaming]);

    const [copied, setCopied] = useState(false);
    const handleCopy = useCallback(async () => {
        const ok = await writeTextToClipboard(code);
        if (!ok) return; // clipboard blocked (permissions / unsupported context)
        setCopied(true);
        setTimeout(() => setCopied(false), 2000);
    }, [code]);

    const handleExpand = useCallback(() => {
        if (!panel) return;
        const artifact: Artifact = {
            id: `mermaid-inline-${hashCode(code)}`,
            type: 'mermaid',
            title: 'Mermaid Diagram',
            language: 'mermaid',
            content: code,
            messageId: '',
        };
        panel.openArtifact(artifact);
        panel.setViewMode('preview');
    }, [panel, code]);

    // No SVG yet: still streaming an incomplete diagram, or an unsupported type.
    // Show the code so the user sees something meaningful in both cases.
    if (!svg) {
        return <AsyncCodeBlock code={code} language="mermaid" className={className} isStreaming={isStreaming} />;
    }

    return (
        <div
            ref={containerRef}
            className={cn(
                'group relative my-4 flex min-h-[120px] w-full select-none items-center justify-center overflow-hidden rounded-xl border border-border bg-background',
                className
            )}
            style={{ cursor: isDragging ? 'grabbing' : 'grab' }}
            data-mermaid-inline
        >
            <div
                className={cn(
                    // The SVG's own max-height fits the whole diagram into view at rest (no
                    // measuring): tall diagrams scale down to ~68vh, small ones stay natural.
                    // Zoom then scales past these bounds; overflow-hidden + pan explore the rest.
                    'flex origin-center items-center justify-center p-4 [&_svg]:h-auto [&_svg]:max-h-[68vh] [&_svg]:max-w-full',
                    !isDragging && 'transition-transform duration-75'
                )}
                style={{ transform }}
                dangerouslySetInnerHTML={{ __html: svg }}
            />

            {/* Zoom / pan controls — surfaced on hover, ignored by the drag handler. */}
            <div
                data-zoompan-ignore
                className="absolute top-2 right-2 z-[5] flex items-center gap-0.5 rounded-md border border-border bg-background/80 p-0.5 opacity-0 backdrop-blur-[2px] transition-opacity group-hover:opacity-100"
            >
                <button
                    type="button"
                    onClick={zoomOut}
                    disabled={scale <= MIN_SCALE}
                    className="flex size-6 items-center justify-center rounded text-muted-foreground hover:text-foreground disabled:opacity-40"
                    title="Zoom out"
                >
                    <ZoomOut className="size-3.5" />
                </button>
                <span className="min-w-[2.5rem] text-center text-xs text-muted-foreground tabular-nums">{Math.round(scale * 100)}%</span>
                <button
                    type="button"
                    onClick={zoomIn}
                    disabled={scale >= MAX_SCALE}
                    className="flex size-6 items-center justify-center rounded text-muted-foreground hover:text-foreground disabled:opacity-40"
                    title="Zoom in"
                >
                    <ZoomIn className="size-3.5" />
                </button>
                <button
                    type="button"
                    onClick={reset}
                    disabled={isReset}
                    className="flex size-6 items-center justify-center rounded text-muted-foreground hover:text-foreground disabled:opacity-40"
                    title="Reset view"
                >
                    <RotateCcw className="size-3.5" />
                </button>
                <span className="mx-0.5 h-4 w-px bg-border" aria-hidden />
                <button
                    type="button"
                    onClick={handleCopy}
                    className="flex size-6 items-center justify-center rounded text-muted-foreground hover:text-foreground"
                    title={copied ? 'Copied!' : 'Copy code'}
                >
                    {copied ? <Check className="size-3.5" /> : <Copy className="size-3.5" />}
                </button>
                {panel && (
                    <button
                        type="button"
                        onClick={handleExpand}
                        className="flex size-6 items-center justify-center rounded text-muted-foreground hover:text-foreground"
                        title="Expand diagram"
                    >
                        <Maximize2 className="size-3.5" />
                    </button>
                )}
            </div>
        </div>
    );
});
