'use client';

import { Button } from '@/components/ui/button';
import { cn } from '@/lib/utils';
import { writeTextToClipboard } from '@/lib/clipboard';
import { PlayIcon, SquareIcon, CopyIcon, CheckIcon, ExternalLinkIcon, AlertCircleIcon, Loader2Icon } from 'lucide-react';
import { memo, useCallback, useEffect, useId, useMemo, useRef, useState } from 'react';
import { useTheme, useI18n } from '@/hooks';
import { useLiveCoding, registerLiveCodingInstance, unregisterLiveCodingInstance, setActiveLiveCodingInstance } from '@/hooks/useLiveCoding';
import { Tooltip, TooltipContent, TooltipProvider, TooltipTrigger } from '@/components/ui/tooltip';
import type { MiniLocation } from '@/lib/strudel';

export interface StrudelBlockProps {
    code: string;
    title?: string;
    className?: string;
}

// Build highlighted code with location markers
function buildHighlightedCode(code: string, miniLocations: MiniLocation[], activeIds: Set<string>): React.ReactNode[] {
    if (miniLocations.length === 0) {
        return [<span key="code">{code}</span>];
    }

    // Sort locations by start position
    const sortedLocs = [...miniLocations].sort((a, b) => a[0] - b[0]);

    const result: React.ReactNode[] = [];
    let lastEnd = 0;

    for (const [start, end] of sortedLocs) {
        // Skip invalid ranges
        if (start < lastEnd || end > code.length) continue;

        // Add text before this location
        if (start > lastEnd) {
            result.push(<span key={`text-${lastEnd}`}>{code.slice(lastEnd, start)}</span>);
        }

        // Add the highlighted span
        const locId = `${start}:${end}`;
        const isActive = activeIds.has(locId);
        result.push(
            <span
                key={locId}
                data-loc-id={locId}
                className={cn('transition-all duration-75 rounded-sm', isActive && 'bg-accent/20 outline outline-1.5 outline-accent')}
            >
                {code.slice(start, end)}
            </span>
        );

        lastEnd = end;
    }

    // Add remaining text
    if (lastEnd < code.length) {
        result.push(<span key={`text-${lastEnd}`}>{code.slice(lastEnd)}</span>);
    }

    return result;
}

export const StrudelBlock = memo(function StrudelBlock({ code, title, className }: StrudelBlockProps) {
    const instanceId = useId();
    const { t } = useI18n();
    const { effectiveTheme } = useTheme();
    const isDark = effectiveTheme === 'dark';

    const [isCopied, setIsCopied] = useState(false);

    const { isPlaying, isReady, isLoading, error, setCode, stop, toggle, audioData, miniLocations, activeLocationIds } = useLiveCoding({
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

    // Update code when prop changes
    useEffect(() => {
        setCode(code);
    }, [code, setCode]);

    // Build highlighted code content with active location markers
    const codeContent = useMemo(() => {
        return buildHighlightedCode(code, miniLocations, activeLocationIds);
    }, [code, miniLocations, activeLocationIds]);

    // Smoothed audio data for elegant transitions
    const smoothedDataRef = useRef<Float32Array>(new Float32Array(32));

    // Spectrum visualization - elegant single-color design
    useEffect(() => {
        const canvas = canvasRef.current;
        if (!canvas) return;

        const ctx = canvas.getContext('2d');
        if (!ctx) return;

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
            ctx.clearRect(0, 0, canvas.width, canvas.height);
            const baseColor = isDark ? 'rgba(152, 195, 121, 0.15)' : 'rgba(80, 161, 79, 0.15)';
            ctx.fillStyle = baseColor;
            for (let i = 0; i < 32; i++) {
                const barWidth = canvas.width / 32 - 2;
                const x = i * (barWidth + 2) + 1;
                ctx.beginPath();
                ctx.roundRect(x, canvas.height - 2, barWidth, 2, 1);
                ctx.fill();
            }
            // Reset smoothed data
            smoothedDataRef.current.fill(0);
            return;
        }

        const draw = () => {
            if (!isPlaying) return;

            const width = canvas.width;
            const height = canvas.height;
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
            <div className="relative overflow-auto max-h-40 p-3 bg-background/50">
                <pre className="whitespace-pre-wrap break-all text-sm font-mono">{codeContent}</pre>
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
                                disabled={!isReady || isLoading}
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
                    <canvas ref={canvasRef} className="w-full h-full" width={256} height={48} />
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
