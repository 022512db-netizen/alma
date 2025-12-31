'use client';

import { cn } from '@/lib/utils';
import { memo, useEffect, useRef, useState, useCallback, useId, useLayoutEffect } from 'react';
import { Infographic } from '@antv/infographic';
import { useTheme } from '@/hooks';
import { Check, Copy, Download } from 'lucide-react';

interface InfographicBlockProps {
    code: string;
    className?: string;
    positionKey?: string;
}

/**
 * Infographic block component that renders AntV Infographic DSL
 * Supports streaming rendering - updates as more content arrives
 */
export const InfographicBlock = memo(function InfographicBlock({ code, className, positionKey }: InfographicBlockProps) {
    // Generate a unique ID for the container to ensure AntV Infographic can distinguish between instances
    const reactId = useId();
    const containerId = `infographic-${positionKey || reactId.replace(/:/g, '-')}`;
    const containerRef = useRef<HTMLDivElement>(null);
    const infographicRef = useRef<Infographic | null>(null);
    const [error, setError] = useState<string | null>(null);
    const [copiedCode, setCopiedCode] = useState(false);
    const { effectiveTheme } = useTheme();
    const isDark = effectiveTheme === 'dark';

    // Track the last rendered code to avoid duplicate renders
    const lastRenderedCodeRef = useRef<string>('');

    const handleCopyCode = useCallback(async () => {
        try {
            await navigator.clipboard.writeText(code);
            setCopiedCode(true);
            setTimeout(() => setCopiedCode(false), 2000);
        } catch (err) {
            console.error('Failed to copy code:', err);
        }
    }, [code]);

    const handleDownloadSvg = useCallback(() => {
        try {
            const svgElement = containerRef.current?.querySelector('svg');
            if (!svgElement) {
                console.error('No SVG element found');
                return;
            }
            // Clone and add xmlns if missing
            const clonedSvg = svgElement.cloneNode(true) as SVGElement;
            if (!clonedSvg.getAttribute('xmlns')) {
                clonedSvg.setAttribute('xmlns', 'http://www.w3.org/2000/svg');
            }
            const svgString = new XMLSerializer().serializeToString(clonedSvg);
            const blob = new Blob([svgString], { type: 'image/svg+xml' });
            const url = URL.createObjectURL(blob);
            const link = document.createElement('a');
            link.href = url;
            link.download = 'infographic.svg';
            document.body.appendChild(link);
            link.click();
            document.body.removeChild(link);
            URL.revokeObjectURL(url);
        } catch (err) {
            console.error('Failed to download SVG:', err);
        }
    }, []);

    // Initialize infographic instance synchronously using useLayoutEffect
    // This ensures the instance is ready before any render effects run
    useLayoutEffect(() => {
        if (!containerRef.current) return;

        // Create new Infographic instance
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
            lastRenderedCodeRef.current = '';
        };
    }, [containerId]);

    // Render/update infographic when code or theme changes
    useEffect(() => {
        if (!infographicRef.current) return;

        // Skip if code is empty or just whitespace
        const trimmedCode = code.trim();
        if (!trimmedCode) return;

        // Prepare code - fix DSL format and inject dark theme if needed
        let finalCode = trimmedCode;

        // Check if the DSL is missing the 'infographic' prefix
        // Valid DSL should start with 'infographic <template-name>'
        const lines = finalCode.split('\n');
        const firstNonEmptyLineIndex = lines.findIndex(line => line.trim().length > 0);
        if (firstNonEmptyLineIndex !== -1) {
            const firstLine = lines[firstNonEmptyLineIndex].trim();
            // If first line doesn't start with 'infographic ', add the prefix
            if (!firstLine.startsWith('infographic ')) {
                // The first line should be the template name, prepend 'infographic '
                lines[firstNonEmptyLineIndex] = 'infographic ' + firstLine;
                finalCode = lines.join('\n');
            }
        }

        // Inject custom Alma theme if no theme is specified
        if (!finalCode.includes('theme ')) {
            const updatedLines = finalCode.split('\n');
            const infographicLineIndex = updatedLines.findIndex(line => line.trim().startsWith('infographic '));
            if (infographicLineIndex !== -1) {
                // Use Alma's color palette with correct DSL syntax
                // Dark: background #282c34, foreground #dcdfe4, primary #61afef
                // Light: background #f8fafc, foreground #1a1a1a, primary #7299a0
                const themeLines = isDark
                    ? [
                          'theme',
                          '  colorBg #282c34',
                          '  colorPrimary #61afef',
                          '  palette #61afef #98c379 #c678dd #e06c75 #d19a66',
                          '  base',
                          '    text',
                          '      fill #dcdfe4',
                      ]
                    : [
                          'theme',
                          '  colorBg #f8fafc',
                          '  colorPrimary #7299a0',
                          '  palette #7299a0 #50a14f #a626a4 #e45649 #c18401',
                          '  base',
                          '    text',
                          '      fill #1a1a1a',
                      ];
                updatedLines.splice(infographicLineIndex + 1, 0, ...themeLines);
                finalCode = updatedLines.join('\n');
            }
        }

        // Skip if code hasn't changed (avoid duplicate renders)
        if (finalCode === lastRenderedCodeRef.current) return;

        try {
            // Render the infographic DSL
            // The library is designed to handle streaming/incomplete DSL gracefully
            infographicRef.current.render(finalCode);
            lastRenderedCodeRef.current = finalCode;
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
                <div className="flex items-center gap-1">
                    <button
                        onClick={handleCopyCode}
                        className="flex items-center gap-1 rounded px-2 py-1 transition-colors hover:bg-muted hover:text-foreground"
                        title={copiedCode ? 'Copied!' : 'Copy source code'}
                    >
                        {copiedCode ? <Check className="size-3.5" /> : <Copy className="size-3.5" />}
                    </button>
                    <button
                        onClick={handleDownloadSvg}
                        className="flex items-center gap-1 rounded px-2 py-1 transition-colors hover:bg-muted hover:text-foreground"
                        title="Download as SVG"
                    >
                        <Download className="size-3.5" />
                    </button>
                </div>
            </div>
            <div className="p-4 overflow-x-auto flex justify-center" data-streamdown="infographic-block-body">
                {error ? (
                    <div className="text-destructive text-sm">{error}</div>
                ) : (
                    <div id={containerId} ref={containerRef} className="min-h-[200px] w-full max-w-[500px] [&_svg]:rounded-lg" />
                )}
            </div>
        </div>
    );
});
