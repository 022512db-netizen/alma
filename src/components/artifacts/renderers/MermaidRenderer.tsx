import { useEffect, useRef, useState, useCallback } from 'react';
import { renderMermaidSVG, type RenderOptions } from 'beautiful-mermaid';
import type { Artifact } from '@/types/artifact';
import { useTheme } from '@/hooks';
import { AlertCircle, Loader2, ZoomIn, ZoomOut, RotateCcw } from 'lucide-react';
import { Button } from '@/components/ui/button';
import { cn } from '@/lib/utils';

interface MermaidRendererProps {
    artifact: Artifact;
}

const MIN_SCALE = 0.25;
const MAX_SCALE = 4;
const ZOOM_STEP = 0.25;

const DIAGRAM_FONT = '-apple-system, BlinkMacSystemFont, "Segoe UI", Roboto, "Helvetica Neue", Arial, sans-serif';

// beautiful-mermaid theming via Alma's own CSS custom properties. Because the
// generated SVG references `var(--background)` / `var(--foreground)` etc. directly,
// the diagram re-colors instantly on light/dark switch with no re-render — the
// tokens cascade into the injected SVG from Alma's :root / .dark scopes.
const BEAUTIFUL_OPTIONS: RenderOptions = {
    bg: 'var(--background)',
    fg: 'var(--foreground)',
    accent: 'var(--primary)',
    border: 'var(--border)',
    muted: 'var(--muted-foreground)',
    transparent: true,
    padding: 24,
};

// beautiful-mermaid hard-codes a Google Fonts `@import` into every SVG (default
// family "Inter"). Alma is an offline-capable desktop app — we don't want a
// network fetch per diagram, nor a webfont that clashes with the app's system
// font. Strip the external imports and pin the diagram text to Alma's own stack.
function sanitizeBeautifulSvg(svg: string): string {
    return svg
        .replace(/\s*@import url\('https:\/\/fonts\.googleapis\.com[^']*'\);/g, '')
        .replace(/font-family:\s*'[^']*',\s*system-ui,\s*sans-serif;/g, `font-family: ${DIAGRAM_FONT};`);
}

export function MermaidRenderer({ artifact }: MermaidRendererProps) {
    const containerRef = useRef<HTMLDivElement>(null);
    const contentRef = useRef<HTMLDivElement>(null);
    const { effectiveTheme } = useTheme();
    const [error, setError] = useState<string | null>(null);
    const [isLoading, setIsLoading] = useState(true);
    const [svg, setSvg] = useState<string>('');
    const [scale, setScale] = useState(1);
    const [position, setPosition] = useState({ x: 0, y: 0 });
    const [isDragging, setIsDragging] = useState(false);
    const lastTouchDistance = useRef<number | null>(null);
    const lastTouchCenter = useRef<{ x: number; y: number } | null>(null);
    const dragStart = useRef<{ x: number; y: number; posX: number; posY: number } | null>(null);

    // Zoom handlers
    const handleZoomIn = useCallback(() => {
        setScale(s => Math.min(MAX_SCALE, s + ZOOM_STEP));
    }, []);

    const handleZoomOut = useCallback(() => {
        setScale(s => Math.max(MIN_SCALE, s - ZOOM_STEP));
    }, []);

    const handleReset = useCallback(() => {
        setScale(1);
        setPosition({ x: 0, y: 0 });
    }, []);

    // Mouse wheel zoom (with ctrl/cmd key)
    const handleWheel = useCallback((e: React.WheelEvent) => {
        if (e.ctrlKey || e.metaKey) {
            e.preventDefault();
            const delta = e.deltaY > 0 ? -ZOOM_STEP : ZOOM_STEP;
            setScale(s => Math.max(MIN_SCALE, Math.min(MAX_SCALE, s + delta)));
        }
    }, []);

    // Touch events for pinch zoom
    const getTouchDistance = (touches: React.TouchList) => {
        if (touches.length < 2) return null;
        const dx = touches[0].clientX - touches[1].clientX;
        const dy = touches[0].clientY - touches[1].clientY;
        return Math.sqrt(dx * dx + dy * dy);
    };

    const getTouchCenter = (touches: React.TouchList) => {
        if (touches.length < 2) return null;
        return {
            x: (touches[0].clientX + touches[1].clientX) / 2,
            y: (touches[0].clientY + touches[1].clientY) / 2,
        };
    };

    const handleTouchStart = useCallback(
        (e: React.TouchEvent) => {
            if (e.touches.length === 2) {
                e.preventDefault();
                lastTouchDistance.current = getTouchDistance(e.touches);
                lastTouchCenter.current = getTouchCenter(e.touches);
            } else if (e.touches.length === 1) {
                // Single touch drag
                dragStart.current = {
                    x: e.touches[0].clientX,
                    y: e.touches[0].clientY,
                    posX: position.x,
                    posY: position.y,
                };
                setIsDragging(true);
            }
        },
        [position]
    );

    const handleTouchMove = useCallback(
        (e: React.TouchEvent) => {
            if (e.touches.length === 2) {
                e.preventDefault();
                const newDistance = getTouchDistance(e.touches);
                if (newDistance && lastTouchDistance.current) {
                    const scaleFactor = newDistance / lastTouchDistance.current;
                    setScale(s => Math.max(MIN_SCALE, Math.min(MAX_SCALE, s * scaleFactor)));
                    lastTouchDistance.current = newDistance;
                }
            } else if (e.touches.length === 1 && isDragging && dragStart.current) {
                const dx = e.touches[0].clientX - dragStart.current.x;
                const dy = e.touches[0].clientY - dragStart.current.y;
                setPosition({
                    x: dragStart.current.posX + dx,
                    y: dragStart.current.posY + dy,
                });
            }
        },
        [isDragging]
    );

    const handleTouchEnd = useCallback(() => {
        lastTouchDistance.current = null;
        lastTouchCenter.current = null;
        dragStart.current = null;
        setIsDragging(false);
    }, []);

    // Mouse drag for panning
    const handleMouseDown = useCallback(
        (e: React.MouseEvent) => {
            e.preventDefault();
            dragStart.current = {
                x: e.clientX,
                y: e.clientY,
                posX: position.x,
                posY: position.y,
            };
            setIsDragging(true);
        },
        [position]
    );

    const handleMouseMove = useCallback(
        (e: React.MouseEvent) => {
            if (isDragging && dragStart.current) {
                const dx = e.clientX - dragStart.current.x;
                const dy = e.clientY - dragStart.current.y;
                setPosition({
                    x: dragStart.current.posX + dx,
                    y: dragStart.current.posY + dy,
                });
            }
        },
        [isDragging]
    );

    const handleMouseUp = useCallback(() => {
        dragStart.current = null;
        setIsDragging(false);
    }, []);

    useEffect(() => {
        let cancelled = false;
        let tempContainer: HTMLDivElement | null = null;

        setError(null);

        // 1. Primary path: beautiful-mermaid renders synchronously to a self-contained
        //    SVG (ELK layout, no DOM injection, instant theme switching via CSS vars).
        //    Zero flash — set the SVG in the same tick.
        try {
            const beautifulSvg = renderMermaidSVG(artifact.content, BEAUTIFUL_OPTIONS);
            if (beautifulSvg && beautifulSvg.includes('<svg')) {
                setSvg(sanitizeBeautifulSvg(beautifulSvg));
                setIsLoading(false);
                return;
            }
        } catch {
            // beautiful-mermaid only covers a subset of diagram types (flowchart, state,
            // sequence, class, ER, xychart). Fall through to classic mermaid for the rest
            // (gantt, pie, mindmap, gitgraph, timeline, …) so nothing regresses.
        }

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
                <Button variant="ghost" size="icon" className="size-7" onClick={handleZoomOut} disabled={scale <= MIN_SCALE}>
                    <ZoomOut className="size-4" />
                </Button>
                <span className="text-xs text-muted-foreground min-w-[3rem] text-center">{Math.round(scale * 100)}%</span>
                <Button variant="ghost" size="icon" className="size-7" onClick={handleZoomIn} disabled={scale >= MAX_SCALE}>
                    <ZoomIn className="size-4" />
                </Button>
                <Button variant="ghost" size="icon" className="size-7" onClick={handleReset} disabled={scale === 1 && position.x === 0 && position.y === 0}>
                    <RotateCcw className="size-4" />
                </Button>
            </div>

            {/* Zoomable content */}
            <div
                ref={containerRef}
                className="flex-1 overflow-hidden touch-none"
                onWheel={handleWheel}
                onTouchStart={handleTouchStart}
                onTouchMove={handleTouchMove}
                onTouchEnd={handleTouchEnd}
                onMouseDown={handleMouseDown}
                onMouseMove={handleMouseMove}
                onMouseUp={handleMouseUp}
                onMouseLeave={handleMouseUp}
                style={{ cursor: isDragging ? 'grabbing' : 'grab' }}
            >
                <div
                    ref={contentRef}
                    className={cn('flex items-center justify-center p-4 min-h-full origin-center', !isDragging && 'transition-transform duration-75')}
                    style={{
                        transform: `translate(${position.x}px, ${position.y}px) scale(${scale})`,
                    }}
                    dangerouslySetInnerHTML={{ __html: svg }}
                />
            </div>
        </div>
    );
}
