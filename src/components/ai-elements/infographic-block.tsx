'use client';

import { cn } from '@/lib/utils';
import { memo, useEffect, useRef, useState } from 'react';
import { Infographic } from '@antv/infographic';
import { useTheme } from '@/hooks';

interface InfographicBlockProps {
    code: string;
    className?: string;
}

/**
 * Infographic block component that renders AntV Infographic DSL
 * Supports streaming rendering - updates as more content arrives
 */
export const InfographicBlock = memo(function InfographicBlock({ code, className }: InfographicBlockProps) {
    const containerRef = useRef<HTMLDivElement>(null);
    const infographicRef = useRef<Infographic | null>(null);
    const [error, setError] = useState<string | null>(null);
    const { effectiveTheme } = useTheme();
    const isDark = effectiveTheme === 'dark';

    // Initialize infographic instance once
    useEffect(() => {
        if (!containerRef.current) return;

        infographicRef.current = new Infographic({
            container: containerRef.current,
            width: '100%',
            height: 'auto',
            editable: false,
        });

        return () => {
            // Cleanup on unmount
            if (infographicRef.current) {
                try {
                    infographicRef.current.destroy?.();
                } catch {
                    // Ignore cleanup errors
                }
                infographicRef.current = null;
            }
        };
    }, []);

    // Render/update infographic when code or theme changes
    useEffect(() => {
        if (!infographicRef.current) return;

        // Skip if code is empty or just whitespace
        const trimmedCode = code.trim();
        if (!trimmedCode) return;

        try {
            // Inject dark theme if in dark mode and no theme is specified
            let finalCode = trimmedCode;
            if (isDark && !trimmedCode.includes('theme ')) {
                // Find the first line (infographic template-name) and inject theme after it
                const lines = trimmedCode.split('\n');
                const firstLineIndex = lines.findIndex(line => line.trim().startsWith('infographic '));
                if (firstLineIndex !== -1) {
                    lines.splice(firstLineIndex + 1, 0, 'theme dark');
                    finalCode = lines.join('\n');
                }
            }

            // Render the infographic DSL
            // The library is designed to handle streaming/incomplete DSL gracefully
            infographicRef.current.render(finalCode);
            setError(null);
        } catch (err) {
            // Don't show errors during streaming - the DSL might be incomplete
            console.debug('Infographic render error (may be incomplete DSL):', err);
        }
    }, [code, isDark]);

    return (
        <div className={cn('my-4 w-full overflow-hidden rounded-xl border border-border bg-background', className)} data-streamdown="infographic-block">
            <div className="flex items-center justify-between bg-muted/80 p-3 text-muted-foreground text-xs" data-streamdown="infographic-block-header">
                <span className="ml-1 font-mono lowercase">infographic</span>
            </div>
            <div className="p-4 overflow-x-auto" data-streamdown="infographic-block-body">
                {error ? <div className="text-destructive text-sm">{error}</div> : <div ref={containerRef} className="min-h-[200px] w-full" />}
            </div>
        </div>
    );
});
