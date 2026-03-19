import { useMemo, useState } from 'react';
import type { Artifact } from '@/types/artifact';
import { AlertCircle, ZoomIn, ZoomOut, RotateCcw } from 'lucide-react';
import { Button } from '@/components/ui/button';
import { OverflowContainer } from '@/components/ui/overflow-container';

interface SvgRendererProps {
    artifact: Artifact;
}

export function SvgRenderer({ artifact }: SvgRendererProps) {
    const [scale, setScale] = useState(1);
    const [error, setError] = useState<string | null>(null);

    const sanitizedSvg = useMemo(() => {
        try {
            // Basic SVG validation
            if (!artifact.content.includes('<svg')) {
                throw new Error('Invalid SVG: missing <svg> tag');
            }

            // Remove potentially dangerous elements/attributes
            let svg = artifact.content;

            // Remove script tags
            svg = svg.replace(/<script\b[^<]*(?:(?!<\/script>)<[^<]*)*<\/script>/gi, '');

            // Remove event handlers
            svg = svg.replace(/\s*on\w+\s*=\s*["'][^"']*["']/gi, '');

            return svg;
        } catch (err) {
            setError(err instanceof Error ? err.message : 'Failed to render SVG');
            return null;
        }
    }, [artifact.content]);

    const handleZoomIn = () => setScale(s => Math.min(s + 0.25, 3));
    const handleZoomOut = () => setScale(s => Math.max(s - 0.25, 0.25));
    const handleReset = () => setScale(1);

    if (error || !sanitizedSvg) {
        return (
            <div className="flex flex-col items-center justify-center h-full p-4 gap-2">
                <AlertCircle className="size-8 text-destructive" />
                <div className="text-destructive text-sm text-center">{error || 'Failed to render SVG'}</div>
            </div>
        );
    }

    return (
        <div className="flex flex-col h-full">
            {/* Zoom controls */}
            <div className="flex items-center justify-center gap-2 p-2 border-b border-border/50">
                <Button size="icon" variant="ghost" className="h-7 w-7" onClick={handleZoomOut}>
                    <ZoomOut className="size-3.5" />
                </Button>
                <span className="text-xs text-muted-foreground w-12 text-center">{Math.round(scale * 100)}%</span>
                <Button size="icon" variant="ghost" className="h-7 w-7" onClick={handleZoomIn}>
                    <ZoomIn className="size-3.5" />
                </Button>
                <Button size="icon" variant="ghost" className="h-7 w-7" onClick={handleReset}>
                    <RotateCcw className="size-3.5" />
                </Button>
            </div>

            {/* SVG content */}
            <OverflowContainer className="flex-1 min-h-0">
                <div className="flex items-center justify-center p-4 min-h-full">
                    <div
                        className="transition-transform duration-200"
                        style={{ transform: `scale(${scale})`, transformOrigin: 'center' }}
                        dangerouslySetInnerHTML={{ __html: sanitizedSvg }}
                    />
                </div>
            </OverflowContainer>
        </div>
    );
}
