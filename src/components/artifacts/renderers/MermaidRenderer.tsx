import { useEffect, useState } from 'react';
import type { Artifact } from '@/types/artifact';
import { useTheme, useZoomPan } from '@/hooks';
import { AlertCircle, Loader2, ZoomIn, ZoomOut, RotateCcw } from 'lucide-react';
import { Button } from '@/components/ui/button';
import { cn } from '@/lib/utils';
import { renderBeautifulMermaid, MERMAID_DIAGRAM_FONT as DIAGRAM_FONT } from '@/lib/mermaidRender';

interface MermaidRendererProps {
    artifact: Artifact;
}

const MIN_SCALE = 0.25;
const MAX_SCALE = 4;
const ZOOM_STEP = 0.25;

export function MermaidRenderer({ artifact }: MermaidRendererProps) {
    const { effectiveTheme } = useTheme();
    const [error, setError] = useState<string | null>(null);
    const [isLoading, setIsLoading] = useState(true);
    const [svg, setSvg] = useState<string>('');
    const { containerRef, scale, isDragging, isReset, transform, zoomIn, zoomOut, reset } = useZoomPan({
        minScale: MIN_SCALE,
        maxScale: MAX_SCALE,
        step: ZOOM_STEP,
        // The panel owns its space — zoom on a bare wheel (no Ctrl/Cmd needed).
        requireModifierForWheel: false,
    });

    useEffect(() => {
        let cancelled = false;
        let tempContainer: HTMLDivElement | null = null;

        setError(null);

        // 1. Primary path: beautiful-mermaid renders synchronously to a self-contained
        //    SVG (ELK layout, no DOM injection, instant theme switching via CSS vars).
        //    Zero flash — set the SVG in the same tick.
        const beautifulSvg = renderBeautifulMermaid(artifact.content);
        if (beautifulSvg) {
            setSvg(beautifulSvg);
            setIsLoading(false);
            return;
        }
        // beautiful-mermaid only covers a subset of diagram types (flowchart, state,
        // sequence, class, ER, xychart). Fall through to classic mermaid for the rest
        // (gantt, pie, mindmap, gitgraph, timeline, …) so nothing regresses.

        // 2. Fallback path: classic mermaid (async), for diagram types beautiful-mermaid
        //    doesn't support yet.
        setIsLoading(true);

        async function renderWithMermaid() {
            try {
                const mermaid = (await import('mermaid')).default;

                mermaid.initialize({
                    startOnLoad: false,
                    theme: effectiveTheme === 'dark' ? 'dark' : 'default',
                    securityLevel: 'loose',
                    fontFamily: DIAGRAM_FONT,
                    // Suppress default error rendering to body
                    suppressErrorRendering: true,
                });

                // Generate unique ID for this render
                const id = `mermaid-${Date.now()}-${Math.random().toString(36).slice(2, 9)}`;

                // Create a temporary container for rendering to prevent mermaid from
                // injecting error elements directly into the body
                tempContainer = document.createElement('div');
                tempContainer.style.position = 'absolute';
                tempContainer.style.left = '-9999px';
                tempContainer.style.top = '-9999px';
                document.body.appendChild(tempContainer);

                // Render the diagram with the container
                const { svg: renderedSvg } = await mermaid.render(id, artifact.content, tempContainer);

                if (!cancelled) {
                    setSvg(renderedSvg);
                    setIsLoading(false);
                }
            } catch (err) {
                if (!cancelled) {
                    setError(err instanceof Error ? err.message : 'Failed to render Mermaid diagram');
                    setIsLoading(false);
                }
            } finally {
                // Clean up temporary container
                if (tempContainer && tempContainer.parentNode) {
                    tempContainer.parentNode.removeChild(tempContainer);
                }
                // Also clean up any stray mermaid error elements that might have been
                // inserted into the body (mermaid sometimes does this on parse errors)
                const strayElements = document.querySelectorAll('svg[id^="mermaid-"], div[id^="dmermaid-"], #d');
                strayElements.forEach(el => {
                    // Only remove if it's a direct child of body and appears to be a mermaid error
                    if (el.parentNode === document.body) {
                        el.parentNode.removeChild(el);
                    }
                });
            }
        }

        renderWithMermaid();

        return () => {
            cancelled = true;
        };
    }, [artifact.content, effectiveTheme]);

    if (isLoading) {
        return (
            <div className="flex items-center justify-center h-full">
                <Loader2 className="size-6 animate-spin text-muted-foreground" />
            </div>
        );
    }

    if (error) {
        return (
            <div className="flex flex-col items-center justify-center h-full p-4 gap-2">
                <AlertCircle className="size-8 text-destructive" />
                <div className="text-destructive text-sm text-center max-w-md">{error}</div>
            </div>
        );
    }

    return (
        <div className="relative h-full flex flex-col overflow-hidden">
            {/* Zoom controls */}
            <div className="absolute top-2 right-2 z-[5] flex items-center gap-1 bg-background/80 backdrop-blur-sm rounded-md border p-1">
                <Button variant="ghost" size="icon" className="size-7" onClick={zoomOut} disabled={scale <= MIN_SCALE}>
                    <ZoomOut className="size-4" />
                </Button>
                <span className="text-xs text-muted-foreground min-w-[3rem] text-center">{Math.round(scale * 100)}%</span>
                <Button variant="ghost" size="icon" className="size-7" onClick={zoomIn} disabled={scale >= MAX_SCALE}>
                    <ZoomIn className="size-4" />
                </Button>
                <Button variant="ghost" size="icon" className="size-7" onClick={reset} disabled={isReset}>
                    <RotateCcw className="size-4" />
                </Button>
            </div>

            {/* Zoomable content */}
            <div ref={containerRef} className="flex-1 overflow-hidden touch-none" style={{ cursor: isDragging ? 'grabbing' : 'grab' }}>
                <div
                    className={cn('flex items-center justify-center p-4 min-h-full origin-center', !isDragging && 'transition-transform duration-75')}
                    style={{ transform }}
                    dangerouslySetInnerHTML={{ __html: svg }}
                />
            </div>
        </div>
    );
}
