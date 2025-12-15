import { useEffect, useRef, useState } from 'react';
import type { Artifact } from '@/types/artifact';
import { useTheme } from '@/hooks';
import { AlertCircle, Loader2 } from 'lucide-react';
import { ScrollArea } from '@/components/ui/scroll-area';

interface MermaidRendererProps {
    artifact: Artifact;
}

export function MermaidRenderer({ artifact }: MermaidRendererProps) {
    const containerRef = useRef<HTMLDivElement>(null);
    const { theme } = useTheme();
    const [error, setError] = useState<string | null>(null);
    const [isLoading, setIsLoading] = useState(true);
    const [svg, setSvg] = useState<string>('');

    useEffect(() => {
        let cancelled = false;

        async function renderMermaid() {
            setIsLoading(true);
            setError(null);

            try {
                // Dynamically import mermaid
                const mermaid = (await import('mermaid')).default;

                // Initialize mermaid with theme
                mermaid.initialize({
                    startOnLoad: false,
                    theme: theme === 'dark' ? 'dark' : 'default',
                    securityLevel: 'loose',
                    fontFamily: '-apple-system, BlinkMacSystemFont, "Segoe UI", Roboto, "Helvetica Neue", Arial, sans-serif',
                });

                // Generate unique ID for this render
                const id = `mermaid-${Date.now()}-${Math.random().toString(36).slice(2, 9)}`;

                // Render the diagram
                const { svg: renderedSvg } = await mermaid.render(id, artifact.content);

                if (!cancelled) {
                    setSvg(renderedSvg);
                    setIsLoading(false);
                }
            } catch (err) {
                if (!cancelled) {
                    setError(err instanceof Error ? err.message : 'Failed to render Mermaid diagram');
                    setIsLoading(false);
                }
            }
        }

        renderMermaid();

        return () => {
            cancelled = true;
        };
    }, [artifact.content, theme]);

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
        <ScrollArea className="h-full">
            <div ref={containerRef} className="flex items-center justify-center p-4 min-h-full" dangerouslySetInnerHTML={{ __html: svg }} />
        </ScrollArea>
    );
}
