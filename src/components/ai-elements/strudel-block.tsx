'use client';

import { Button } from '@/components/ui/button';
import { cn } from '@/lib/utils';
import { writeTextToClipboard } from '@/lib/clipboard';
import { highlightCode } from '@/lib/shikiHighlighter';
import { PlayIcon, SquareIcon, CopyIcon, CheckIcon, ExternalLinkIcon, AlertCircleIcon, Loader2Icon } from 'lucide-react';
import { memo, useCallback, useEffect, useId, useRef, useState } from 'react';
import { useTheme, useI18n } from '@/hooks';
import { useLiveCoding, registerLiveCodingInstance, unregisterLiveCodingInstance, setActiveLiveCodingInstance } from '@/hooks/useLiveCoding';
import { Tooltip, TooltipContent, TooltipProvider, TooltipTrigger } from '@/components/ui/tooltip';
import type { MiniLocation } from '@/lib/strudel';

export interface StrudelBlockProps {
    code: string;
    title?: string;
    className?: string;
}

// Map a global character offset in the rendered code to a text node + local offset
function resolveTextOffset(root: HTMLElement, target: number): { node: Text; offset: number } | null {
    const walker = document.createTreeWalker(root, NodeFilter.SHOW_TEXT);
    let consumed = 0;
    let lastNode: Text | null = null;
    let node = walker.nextNode() as Text | null;
    while (node) {
        if (target <= consumed + node.data.length) {
            return { node, offset: target - consumed };
        }
        consumed += node.data.length;
        lastNode = node;
        node = walker.nextNode() as Text | null;
    }
    return lastNode ? { node: lastNode, offset: lastNode.data.length } : null;
}

// Build overlay highlights for active locations by measuring the real glyph rects
function buildActiveOverlays(miniLocations: MiniLocation[], activeIds: Set<string>, codeRef: React.RefObject<HTMLElement | null>): React.ReactNode[] {
    const codeElement = codeRef.current;
    if (!codeElement || miniLocations.length === 0 || activeIds.size === 0) {
        return [];
    }

    const overlays: React.ReactNode[] = [];
    const containerRect = codeElement.getBoundingClientRect();

    for (const [start, end] of miniLocations) {
        const locId = `${start}:${end}`;
        if (!activeIds.has(locId)) continue;

        const startPos = resolveTextOffset(codeElement, start);
        const endPos = resolveTextOffset(codeElement, end);
        if (!startPos || !endPos) continue;

        const range = document.createRange();
        range.setStart(startPos.node, startPos.offset);
        range.setEnd(endPos.node, endPos.offset);

        // Ranges spanning several syntax tokens yield one rect per token;
        // merge rects on the same visual line so each line gets a single box
        const lineRects: { left: number; top: number; right: number; bottom: number }[] = [];
        for (const rect of range.getClientRects()) {
            if (rect.width === 0 || rect.height === 0) continue;
            const last = lineRects[lineRects.length - 1];
            if (last && Math.abs(last.top - rect.top) < 1) {
                last.left = Math.min(last.left, rect.left);
                last.right = Math.max(last.right, rect.right);
                last.bottom = Math.max(last.bottom, rect.bottom);
            } else {
                lineRects.push({ left: rect.left, top: rect.top, right: rect.right, bottom: rect.bottom });
            }
        }

        lineRects.forEach((rect, index) => {
            overlays.push(
                <div
                    key={`${locId}:${index}`}
                    className="absolute pointer-events-none rounded-sm bg-accent/20 outline outline-1 outline-accent transition-opacity duration-75"
                    style={{
                        left: rect.left - containerRect.left,
                        top: rect.top - containerRect.top,
                        width: Math.max(rect.right - rect.left, 4),
                        height: rect.bottom - rect.top,
                    }}
                />
            );
        });
    }

    return overlays;
}

const escapeHtml = (value: string) => value.replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;');
/** Same DOM shape as Shiki's output (<pre><code>…</code></pre>) so swapping in the highlight is height-neutral. */
const plainCodeHtml = (value: string) => `<pre><code>${escapeHtml(value)}</code></pre>`;

export const StrudelBlock = memo(function StrudelBlock({ code, title, className }: StrudelBlockProps) {
    const instanceId = useId();
    const { t } = useI18n();
    const { effectiveTheme } = useTheme();
    const isDark = effectiveTheme === 'dark';

    // Start with the plain code in the same <pre><code> shape Shiki produces, so
    // the block has its final height on first paint; the highlighted markup then
    // swaps in without moving anything below it (an empty <code> until the async
    // highlight landed grew the row by ~200 px right after mount while scrolling).
    const [highlightedHtml, setHighlightedHtml] = useState<string>(() => plainCodeHtml(code));
    const [isCopied, setIsCopied] = useState(false);
    const [activeOverlays, setActiveOverlays] = useState<React.ReactNode[]>([]);
    const codeRef = useRef<HTMLElement>(null);
    const codeContainerRef = useRef<HTMLDivElement>(null);

    const { isPlaying, isLoading, error, setCode, stop, toggle, audioData, miniLocations, activeLocationIds } = useLiveCoding({
        initialCode: code,
        autoPlay: false,
    });

    const canvasRef = useRef<HTMLCanvasElement>(null);
    const animationFrameRef = useRef<number | null>(null);

    // Register this instance for global playback management
    useEffect(() => {
        registerLiveCodingInstance(instanceId, stop);
        return () => {
            unregisterLiveCodingInstance(instanceId);
        };
    }, [instanceId, stop]);

    // Highlight code with Shiki
    useEffect(() => {
        highlightCode(code, 'javascript', isDark)
            .then(html => setHighlightedHtml(html))
            .catch(() => setHighlightedHtml(''));
    }, [code, isDark]);

    // Auto-scroll to bottom when code changes (during streaming)
    useEffect(() => {
        if (codeContainerRef.current) {
            codeContainerRef.current.scrollTop = codeContainerRef.current.scrollHeight;
        }
    }, [code]);

    // Update code when prop changes
    useEffect(() => {
        setCode(code);
    }, [code, setCode]);

    // Update active overlays when playing
    useEffect(() => {
        if (!isPlaying || activeLocationIds.size === 0) {
            setActiveOverlays([]);
            return;
        }
        const overlays = buildActiveOverlays(miniLocations, activeLocationIds, codeRef);
        setActiveOverlays(overlays);
    }, [code, miniLocations, activeLocationIds, isPlaying]);

    // Smoothed audio data for elegant transitions
    const smoothedDataRef = useRef<Float32Array>(new Float32Array(32));

    // Spectrum visualization - elegant single-color design
    useEffect(() => {
        const canvas = canvasRef.current;
        if (!canvas) return;

        const ctx = canvas.getContext('2d');
        if (!ctx) return;

        // Match the backing store to the displayed size so bars stay crisp at any width/DPR
        const prepareCanvas = () => {
            const dpr = window.devicePixelRatio || 1;
            const rect = canvas.getBoundingClientRect();
            const pixelWidth = Math.max(1, Math.round(rect.width * dpr));
            const pixelHeight = Math.max(1, Math.round(rect.height * dpr));
            if (canvas.width !== pixelWidth || canvas.height !== pixelHeight) {
                canvas.width = pixelWidth;
                canvas.height = pixelHeight;
            }
            ctx.setTransform(dpr, 0, 0, dpr, 0, 0);
            return { width: rect.width, height: rect.height };
        };

        // Initialize smoothed data
        if (smoothedDataRef.current.length !== 32) {
            smoothedDataRef.current = new Float32Array(32);
        }

        if (!isPlaying) {
            if (animationFrameRef.current) {
                cancelAnimationFrame(animationFrameRef.current);
                animationFrameRef.current = null;
            }
            // Draw idle state - subtle baseline
            const drawIdle = () => {
                const { width, height } = prepareCanvas();
                ctx.clearRect(0, 0, width, height);
                const baseColor = isDark ? 'rgba(152, 195, 121, 0.15)' : 'rgba(80, 161, 79, 0.15)';
                ctx.fillStyle = baseColor;
                for (let i = 0; i < 32; i++) {
                    const barWidth = width / 32 - 2;
                    const x = i * (barWidth + 2) + 1;
                    ctx.beginPath();
                    ctx.roundRect(x, height - 2, barWidth, 2, 1);
                    ctx.fill();
                }
            };
            drawIdle();
            // Reset smoothed data
            smoothedDataRef.current.fill(0);
            const resizeObserver = new ResizeObserver(drawIdle);
            resizeObserver.observe(canvas);
            return () => resizeObserver.disconnect();
        }

        const draw = () => {
            if (!isPlaying) return;

            const { width, height } = prepareCanvas();
            const barCount = 32;
            const barWidth = width / barCount - 2;
            const barGap = 2;

            ctx.clearRect(0, 0, width, height);

            // Colors - single green color
            const primaryColor = isDark ? '#98c379' : '#50a14f';

            // Audio data normalization
            const minDb = -70;
            const maxDb = -20;

            for (let i = 0; i < barCount; i++) {
                // Sample from audio data with some frequency weighting
                const dataIndex = Math.floor(Math.pow(i / barCount, 1.5) * Math.min(audioData.length, 256));
                const dbValue = audioData[dataIndex] ?? -100;

                // Normalize to 0-1
                const rawNormalized = Math.max(0, Math.min(1, (dbValue - minDb) / (maxDb - minDb)));

                // Smooth transition (ease towards target value)
                const smoothing = 0.35;
                smoothedDataRef.current[i] += (rawNormalized - smoothedDataRef.current[i]) * smoothing;
                const normalized = smoothedDataRef.current[i];

                // Bar dimensions
                const minBarHeight = 2;
                const maxBarHeight = height - 4;
                const barHeight = minBarHeight + normalized * maxBarHeight;

                const x = i * (barWidth + barGap) + 1;
                const y = height - barHeight;

                // Draw crisp bar - solid color, no glow
                ctx.fillStyle = primaryColor;
                ctx.globalAlpha = 0.5 + normalized * 0.5;
                ctx.beginPath();
                ctx.roundRect(x, y, barWidth, barHeight, [2, 2, 0, 0]);
                ctx.fill();
                ctx.globalAlpha = 1;
            }

            animationFrameRef.current = requestAnimationFrame(draw);
        };

        draw();

        return () => {
            if (animationFrameRef.current) {
                cancelAnimationFrame(animationFrameRef.current);
                animationFrameRef.current = null;
            }
        };
    }, [isPlaying, audioData, isDark]);

    const handleToggle = useCallback(async () => {
        if (!isPlaying) {
            setActiveLiveCodingInstance(instanceId);
        }
        await toggle();
    }, [instanceId, isPlaying, toggle]);

    const handleCopy = useCallback(async () => {
        try {
            await writeTextToClipboard(code);
            setIsCopied(true);
            setTimeout(() => setIsCopied(false), 2000);
        } catch (err) {
            console.error('Failed to copy:', err);
        }
    }, [code]);

    const handleOpenEditor = useCallback(() => {
        // Open in Live Coding window
        if (window.liveCodingWindow) {
            window.liveCodingWindow.open(code);
        }
    }, [code]);

    const displayTitle = title || t('liveCoding.musicSnippet', 'Music Snippet');

    return (
        <div
            className={cn(
                'relative w-full overflow-hidden rounded-lg border bg-card text-card-foreground shadow-sm',
                isPlaying && 'ring-1 ring-accent/50',
                error && 'border-destructive/50',
                className
            )}
            data-strudel-block
        >
            {/* Header */}
            <div className="flex items-center justify-between px-3 py-2 border-b bg-muted/30">
                <div className="flex items-center gap-2">
                    <div className={cn('w-2 h-2 rounded-full', isPlaying ? 'bg-accent animate-pulse' : error ? 'bg-destructive' : 'bg-muted-foreground/50')} />
                    <span className="text-xs font-medium text-muted-foreground">{displayTitle}</span>
                </div>
                <div className="flex items-center gap-1">
                    <TooltipProvider delayDuration={300}>
                        <Tooltip>
                            <TooltipTrigger asChild>
                                <Button variant="ghost" size="icon" className="h-6 w-6" onClick={handleCopy}>
                                    {isCopied ? <CheckIcon className="h-3 w-3" /> : <CopyIcon className="h-3 w-3" />}
                                </Button>
                            </TooltipTrigger>
                            <TooltipContent side="top">
                                <p>{t('common.copy', 'Copy')}</p>
                            </TooltipContent>
                        </Tooltip>
                    </TooltipProvider>
                    <TooltipProvider delayDuration={300}>
                        <Tooltip>
                            <TooltipTrigger asChild>
                                <Button variant="ghost" size="icon" className="h-6 w-6" onClick={handleOpenEditor}>
                                    <ExternalLinkIcon className="h-3 w-3" />
                                </Button>
                            </TooltipTrigger>
                            <TooltipContent side="top">
                                <p>{t('liveCoding.openInEditor', 'Open in Editor')}</p>
                            </TooltipContent>
                        </Tooltip>
                    </TooltipProvider>
                </div>
            </div>

            {/* Code Display */}
            <div ref={codeContainerRef} className="relative overflow-auto max-h-64 p-3 bg-background/50">
                <div className="relative">
                    {/* Always use the same DOM structure to avoid re-render flashing */}
                    <code
                        ref={codeRef}
                        className="block whitespace-pre-wrap break-all text-sm font-mono [&_pre]:!bg-transparent [&_pre]:!p-0 [&_pre]:!m-0"
                        data-strudel-code
                        dangerouslySetInnerHTML={{
                            __html: highlightedHtml,
                        }}
                    />
                    {/* Active location overlay highlights */}
                    {activeOverlays}
                </div>
            </div>

            {/* Controls & Visualization */}
            <div className="flex items-center gap-3 px-3 py-2 border-t bg-muted/30">
                {/* Play/Stop Button */}
                <TooltipProvider delayDuration={300}>
                    <Tooltip>
                        <TooltipTrigger asChild>
                            <Button
                                variant={isPlaying ? 'default' : 'outline'}
                                size="icon"
                                className={cn('h-8 w-8 rounded-full transition-all', isPlaying && 'bg-accent hover:bg-accent/90 text-accent-foreground')}
                                onClick={handleToggle}
                                disabled={isLoading}
                            >
                                {isLoading ? (
                                    <Loader2Icon className="h-4 w-4 animate-spin" />
                                ) : isPlaying ? (
                                    <SquareIcon className="h-3 w-3" />
                                ) : (
                                    <PlayIcon className="h-4 w-4 ml-0.5" />
                                )}
                            </Button>
                        </TooltipTrigger>
                        <TooltipContent side="top">
                            <p>{isPlaying ? t('liveCoding.stop', 'Stop') : t('liveCoding.play', 'Play')}</p>
                        </TooltipContent>
                    </Tooltip>
                </TooltipProvider>

                {/* Spectrum Visualization */}
                <div className="flex-1 h-8 rounded-md overflow-hidden bg-background/30">
                    <canvas ref={canvasRef} className="w-full h-full" />
                </div>

                {/* Error Indicator */}
                {error && (
                    <TooltipProvider delayDuration={300}>
                        <Tooltip>
                            <TooltipTrigger asChild>
                                <div className="flex items-center text-destructive">
                                    <AlertCircleIcon className="h-4 w-4" />
                                </div>
                            </TooltipTrigger>
                            <TooltipContent side="top" className="max-w-xs">
                                <p className="text-xs">{error.message}</p>
                            </TooltipContent>
                        </Tooltip>
                    </TooltipProvider>
                )}
            </div>
        </div>
    );
});

export default StrudelBlock;
