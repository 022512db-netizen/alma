'use client';

import { cn } from '@/lib/utils';
import { memo, useEffect, useRef, useState, useCallback, useId, useLayoutEffect } from 'react';
import { Infographic } from '@antv/infographic';
import { useTheme } from '@/hooks';
import { Check, Copy, Download, Image, RotateCcw, ZoomIn, ZoomOut } from 'lucide-react';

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
    const [copiedPng, setCopiedPng] = useState(false);
    const { effectiveTheme } = useTheme();
    const isDark = effectiveTheme === 'dark';

    // Track the last rendered code to avoid duplicate renders
    const lastRenderedCodeRef = useRef<string>('');

    // Zoom and pan state
    const [scale, setScale] = useState(1);
    const [translate, setTranslate] = useState({ x: 0, y: 0 });
    const [isDragging, setIsDragging] = useState(false);
    const dragStartRef = useRef({ x: 0, y: 0 });
    const translateStartRef = useRef({ x: 0, y: 0 });
    const wrapperRef = useRef<HTMLDivElement>(null);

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

    const handleCopyPng = useCallback(async () => {
        try {
            if (!infographicRef.current) {
                console.error('No infographic instance');
                return;
            }

            // Use the library's built-in toDataURL method
            const dataUrl = await infographicRef.current.toDataURL({ type: 'png', pixelRatio: 2 });

            // Use Electron's clipboard API
            await window.electronClipboard.writeImage(dataUrl);
            setCopiedPng(true);
            setTimeout(() => setCopiedPng(false), 2000);
        } catch (err) {
            console.error('Failed to copy PNG:', err);
        }
    }, []);

    // Zoom handlers
    const handleZoomIn = useCallback(() => {
        setScale(s => Math.min(s * 1.2, 5));
    }, []);

    const handleZoomOut = useCallback(() => {
        setScale(s => Math.max(s / 1.2, 0.2));
    }, []);

    const handleResetZoom = useCallback(() => {
        setScale(1);
        setTranslate({ x: 0, y: 0 });
    }, []);

    // Mouse wheel zoom (with Ctrl/Cmd)
    const handleWheel = useCallback((e: React.WheelEvent) => {
        if (e.ctrlKey || e.metaKey) {
            e.preventDefault();
            const delta = e.deltaY > 0 ? 0.9 : 1.1;
            setScale(s => Math.min(Math.max(s * delta, 0.2), 5));
        }
    }, []);

    // Pan handlers
    const handleMouseDown = useCallback(
        (e: React.MouseEvent) => {
            if (e.button !== 0) return; // Only left click
            setIsDragging(true);
            dragStartRef.current = { x: e.clientX, y: e.clientY };
            translateStartRef.current = { ...translate };
        },
        [translate]
    );

    const handleMouseMove = useCallback(
        (e: React.MouseEvent) => {
            if (!isDragging) return;
            const dx = e.clientX - dragStartRef.current.x;
            const dy = e.clientY - dragStartRef.current.y;
            setTranslate({
                x: translateStartRef.current.x + dx,
                y: translateStartRef.current.y + dy,
            });
        },
        [isDragging]
    );

    const handleMouseUp = useCallback(() => {
        setIsDragging(false);
    }, []);

    const handleMouseLeave = useCallback(() => {
        setIsDragging(false);
    }, []);

    const isZoomed = scale !== 1 || translate.x !== 0 || translate.y !== 0;

    // Initialize infographic instance synchronously using useLayoutEffect
    // This ensures the instance is ready before any render effects run
    useLayoutEffect(() => {
        if (!containerRef.current) return;

        // Create new Infographic instance
        infographicRef.current = new Infographic({
            container: containerRef.current,
            width: 500,
            padding: 0,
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

        // Fix incorrect template names generated by LLM
        // e.g., "hierarchy-tree-curved-line-rounded-rect-node" -> "hierarchy-tree"
        const validTemplates = [
            'hierarchy-tree',
            'hierarchy-mindmap',
            'list-row',
            'list-column',
            'list-grid',
            'list-pyramid',
            'list-sector',
            'list-waterfall',
            'sequence-steps',
            'sequence-timeline',
            'sequence-circular',
            'sequence-pyramid',
            'sequence-mountain',
            'sequence-snake-steps',
            'sequence-zigzag-steps',
            'sequence-ascending-steps',
            'sequence-horizontal-zigzag',
            'sequence-circle-arrows',
            'sequence-roadmap-vertical',
            'sequence-filter-mesh',
            'sequence-color-snake-steps',
            'sequence-stairs-front',
            'sequence-ascending-stairs-3d',
            'sequence-cylinders-3d',
            'sequence-zigzag-pucks-3d',
            'chart-bar',
            'chart-column',
            'chart-line',
            'chart-pie',
            'chart-wordcloud',
            'relation-circle',
            'relation-network',
            'compare-hierarchy-left-right',
            'compare-hierarchy-row',
            'quadrant',
        ];
        {
            const codeLines = finalCode.split('\n');
            const infographicLineIdx = codeLines.findIndex(line => line.trim().startsWith('infographic '));
            if (infographicLineIdx !== -1) {
                const infographicLine = codeLines[infographicLineIdx].trim();
                const templateName = infographicLine.replace('infographic ', '').trim();
                // Try to find a matching valid template
                const matchedTemplate = validTemplates.find(t => templateName.startsWith(t));
                if (matchedTemplate && matchedTemplate !== templateName) {
                    codeLines[infographicLineIdx] = codeLines[infographicLineIdx].replace(templateName, matchedTemplate);
                    finalCode = codeLines.join('\n');
                }
            }
        }

        // Fix 'root' to 'items' for hierarchy templates
        // LLM sometimes uses "root" instead of "items" for tree data
        {
            const codeLines = finalCode.split('\n');
            const infographicLineIdx = codeLines.findIndex(line => line.trim().startsWith('infographic '));
            if (infographicLineIdx !== -1) {
                const templateName = codeLines[infographicLineIdx].trim().replace('infographic ', '');
                if (templateName.startsWith('hierarchy-')) {
                    // Find 'root' under 'data' and rename to 'items'
                    const dataLineIdx = codeLines.findIndex(line => line.trim() === 'data');
                    if (dataLineIdx !== -1) {
                        const dataIndent = codeLines[dataLineIdx].match(/^(\s*)/)?.[1]?.length || 0;
                        for (let i = dataLineIdx + 1; i < codeLines.length; i++) {
                            const line = codeLines[i];
                            const lineIndent = line.match(/^(\s*)/)?.[1]?.length || 0;
                            const trimmed = line.trim();
                            // Stop if we exit data block
                            if (trimmed && lineIndent <= dataIndent) break;
                            // Replace 'root' with 'items' and wrap in array format
                            if (trimmed === 'root' || trimmed.startsWith('root ')) {
                                codeLines[i] = line.replace(/^(\s*)root/, '$1items\n$1  -');
                                finalCode = codeLines.join('\n');
                                break;
                            }
                        }
                    }
                }
            }
        }

        // Fix incorrectly nested theme (LLM sometimes puts theme inside data)
        // Theme should be at root level, not inside data block
        {
            const codeLines = finalCode.split('\n');
            const dataLineIndex = codeLines.findIndex(line => line.trim() === 'data' || line.trim().startsWith('data '));
            if (dataLineIndex !== -1) {
                const dataIndent = codeLines[dataLineIndex].match(/^(\s*)/)?.[1]?.length || 0;
                // Look for theme inside data block (indented more than data)
                let themeStartIndex = -1;
                let themeEndIndex = -1;
                for (let i = dataLineIndex + 1; i < codeLines.length; i++) {
                    const line = codeLines[i];
                    const lineIndent = line.match(/^(\s*)/)?.[1]?.length || 0;
                    const trimmedLine = line.trim();
                    // If we hit a line at same or less indent than data, we're out of data block
                    if (trimmedLine && lineIndent <= dataIndent) break;
                    // Found theme inside data
                    if (trimmedLine === 'theme' || trimmedLine.startsWith('theme ')) {
                        themeStartIndex = i;
                        const themeIndent = lineIndent;
                        // Find end of theme block
                        for (let j = i + 1; j < codeLines.length; j++) {
                            const nextLine = codeLines[j];
                            const nextIndent = nextLine.match(/^(\s*)/)?.[1]?.length || 0;
                            const nextTrimmed = nextLine.trim();
                            // Theme block ends when we hit a line at same or less indent
                            if (nextTrimmed && nextIndent <= themeIndent) {
                                themeEndIndex = j;
                                break;
                            }
                        }
                        if (themeEndIndex === -1) themeEndIndex = codeLines.length;
                        break;
                    }
                }
                // If theme was found inside data, extract and move it
                if (themeStartIndex !== -1) {
                    const themeBlock = codeLines.slice(themeStartIndex, themeEndIndex);
                    // Remove indentation to make it root level
                    const themeIndent = themeBlock[0].match(/^(\s*)/)?.[1]?.length || 0;
                    const fixedThemeBlock = themeBlock.map(line => {
                        const lineIndent = line.match(/^(\s*)/)?.[1]?.length || 0;
                        return line.slice(Math.min(lineIndent, themeIndent));
                    });
                    // Remove theme from inside data
                    codeLines.splice(themeStartIndex, themeEndIndex - themeStartIndex);
                    // Find infographic line and insert theme after it
                    const infographicIdx = codeLines.findIndex(line => line.trim().startsWith('infographic '));
                    if (infographicIdx !== -1) {
                        codeLines.splice(infographicIdx + 1, 0, ...fixedThemeBlock);
                    }
                    finalCode = codeLines.join('\n');
                }
            }
        }

        // Inject custom Alma theme if no theme is specified
        // Check for 'theme' keyword anywhere in the DSL
        const hasTheme = finalCode.split('\n').some(line => line.trim() === 'theme' || line.trim().startsWith('theme '));
        if (!hasTheme) {
            const updatedLines = finalCode.split('\n');
            const infographicLineIndex = updatedLines.findIndex(line => line.trim().startsWith('infographic '));
            if (infographicLineIndex !== -1) {
                // Use Alma's color palette with correct DSL syntax
                // Dark: background #282c34, foreground #dcdfe4, primary #61afef
                // Light: background #f8fafc, foreground #1a1a1a, primary #7299a0
                const themeLines = isDark
                    ? [
                          'theme',
                          '  colorBg transparent',
                          '  colorPrimary #61afef',
                          '  palette #61afef #98c379 #c678dd #e06c75 #d19a66',
                          '  base',
                          '    text',
                          '      fill #dcdfe4',
                      ]
                    : [
                          'theme',
                          '  colorBg transparent',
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

        // Debug: log the transformed DSL
        console.debug('Infographic DSL after transformation:\n', finalCode);

        try {
            // Render the infographic DSL
            // The library is designed to handle streaming/incomplete DSL gracefully
            infographicRef.current.render(finalCode);
            lastRenderedCodeRef.current = finalCode;
            setError(null);
        } catch (err) {
            // Log all errors for debugging
            console.error('Infographic render error:', err);
        }
    }, [code, isDark]);

    return (
        <div className={cn('my-4 w-full overflow-hidden rounded-xl border border-border bg-background', className)} data-streamdown="infographic-block">
            <div className="flex items-center justify-between bg-muted/80 p-3 text-muted-foreground text-xs" data-streamdown="infographic-block-header">
                <span className="ml-1 font-mono lowercase">infographic</span>
                <div className="flex items-center gap-1">
                    <button
                        onClick={handleZoomOut}
                        className="flex items-center gap-1 rounded px-2 py-1 transition-colors hover:bg-muted hover:text-foreground"
                        title="Zoom out"
                    >
                        <ZoomOut className="size-3.5" />
                    </button>
                    <button
                        onClick={handleZoomIn}
                        className="flex items-center gap-1 rounded px-2 py-1 transition-colors hover:bg-muted hover:text-foreground"
                        title="Zoom in"
                    >
                        <ZoomIn className="size-3.5" />
                    </button>
                    {isZoomed && (
                        <button
                            onClick={handleResetZoom}
                            className="flex items-center gap-1 rounded px-2 py-1 transition-colors hover:bg-muted hover:text-foreground"
                            title="Reset zoom"
                        >
                            <RotateCcw className="size-3.5" />
                        </button>
                    )}
                    <div className="mx-1 h-4 w-px bg-border" />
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
                    <button
                        onClick={handleCopyPng}
                        className="flex items-center gap-1 rounded px-2 py-1 transition-colors hover:bg-muted hover:text-foreground"
                        title={copiedPng ? 'Copied!' : 'Copy as PNG'}
                    >
                        {copiedPng ? <Check className="size-3.5" /> : <Image className="size-3.5" />}
                    </button>
                </div>
            </div>
            <div
                className="overflow-hidden flex justify-center"
                data-streamdown="infographic-block-body"
                ref={wrapperRef}
                onWheel={handleWheel}
                onMouseDown={handleMouseDown}
                onMouseMove={handleMouseMove}
                onMouseUp={handleMouseUp}
                onMouseLeave={handleMouseLeave}
                style={{ cursor: isDragging ? 'grabbing' : 'grab' }}
            >
                {error ? (
                    <div className="text-destructive text-sm">{error}</div>
                ) : (
                    <div
                        id={containerId}
                        ref={containerRef}
                        className="py-4 [&_svg]:rounded-lg select-none"
                        style={{
                            transform: `translate(${translate.x}px, ${translate.y}px) scale(${scale})`,
                            transformOrigin: 'center center',
                            transition: isDragging ? 'none' : 'transform 0.1s ease-out',
                        }}
                    />
                )}
            </div>
        </div>
    );
});
