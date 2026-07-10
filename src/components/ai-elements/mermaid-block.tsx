'use client';

import { memo, useState, useEffect, useRef, useContext, useCallback } from 'react';
import { Maximize2 } from 'lucide-react';
import { cn } from '@/lib/utils';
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
 * - While streaming, the diagram source is usually incomplete → render throws →
 *   we show the raw code block until it parses, gating out mid-stream flicker.
 * - Unsupported diagram types (pie/gantt/mindmap/…) also render as null here; the
 *   code block stays, and "expand" opens the panel where classic mermaid can render.
 * - Click-to-expand opens the artifact panel (zoom/pan) when a panel context exists;
 *   it degrades gracefully to a plain inline diagram when it doesn't.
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

    const canExpand = !!panel;

    return (
        <div className={cn('group relative my-4 w-full overflow-hidden rounded-xl border border-border bg-background', className)} data-mermaid-inline>
            <div
                className={cn(
                    'flex justify-center overflow-auto p-4',
                    // Keep the chat compact; expand for the full, zoomable view.
                    'max-h-[70vh]',
                    '[&_svg]:h-auto [&_svg]:max-w-full',
                    canExpand && 'cursor-zoom-in'
                )}
                onClick={canExpand ? handleExpand : undefined}
                dangerouslySetInnerHTML={{ __html: svg }}
            />
            {canExpand && (
                <button
                    type="button"
                    onClick={handleExpand}
                    className="absolute top-2 right-2 flex items-center gap-1 rounded-md border border-border bg-background/80 px-2 py-1 text-xs text-muted-foreground opacity-0 backdrop-blur-[2px] transition-opacity hover:text-foreground group-hover:opacity-100"
                    title="Expand diagram"
                >
                    <Maximize2 className="size-3.5" />
                </button>
            )}
        </div>
    );
});
