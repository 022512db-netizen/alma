'use client';

import { Button } from '@/components/ui/button';
import { cn } from '@/lib/utils';
import { writeTextToClipboard } from '@/lib/clipboard';
import { highlightCode } from '@/lib/shikiHighlighter';
import { PlayIcon, SquareIcon, CopyIcon, CheckIcon, ExternalLinkIcon, AlertCircleIcon, Loader2Icon } from 'lucide-react';
import { memo, useCallback, useEffect, useId, useMemo, useRef, useState } from 'react';
import { useTheme, useI18n } from '@/hooks';
import { useLiveCoding, registerLiveCodingInstance, unregisterLiveCodingInstance, setActiveLiveCodingInstance } from '@/hooks/useLiveCoding';
import { Tooltip, TooltipContent, TooltipProvider, TooltipTrigger } from '@/components/ui/tooltip';

export interface StrudelBlockProps {
    code: string;
    title?: string;
    className?: string;
}

export const StrudelBlock = memo(function StrudelBlock({ code, title, className }: StrudelBlockProps) {
    const instanceId = useId();
    const { t } = useI18n();
    const { effectiveTheme } = useTheme();
    const isDark = effectiveTheme === 'dark';

    const [highlightedHtml, setHighlightedHtml] = useState<string>('');
    const [isCopied, setIsCopied] = useState(false);

    const { isPlaying, isReady, isLoading, error, setCode, stop, toggle, audioData } = useLiveCoding({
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

    // Highlight code
    useEffect(() => {
        highlightCode(code, 'javascript', isDark)
            .then(html => setHighlightedHtml(html))
            .catch(() => setHighlightedHtml(''));
    }, [code, isDark]);

    // Update code when prop changes
    useEffect(() => {
        setCode(code);
    }, [code, setCode]);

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

            // Colors - single green color with opacity variations
            const primaryColor = isDark ? '#98c379' : '#50a14f';
            const glowColor = isDark ? 'rgba(152, 195, 121, 0.3)' : 'rgba(80, 161, 79, 0.3)';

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
                const smoothing = 0.3; // Lower = smoother
                smoothedDataRef.current[i] += (rawNormalized - smoothedDataRef.current[i]) * smoothing;
                const normalized = smoothedDataRef.current[i];

                // Bar dimensions
                const minBarHeight = 2;
                const maxBarHeight = height - 4;
                const barHeight = minBarHeight + normalized * maxBarHeight;

                const x = i * (barWidth + barGap) + 1;
                const y = height - barHeight;

                // Draw glow/shadow first (subtle)
                if (normalized > 0.1) {
                    ctx.fillStyle = glowColor;
                    ctx.beginPath();
                    ctx.roundRect(x - 1, y + 1, barWidth + 2, barHeight, [barWidth / 2, barWidth / 2, 0, 0]);
                    ctx.fill();
                }

                // Draw main bar with opacity based on level
                const opacity = 0.4 + normalized * 0.6;
                ctx.fillStyle = isDark ? `rgba(152, 195, 121, ${opacity})` : `rgba(80, 161, 79, ${opacity})`;
                ctx.beginPath();
                ctx.roundRect(x, y, barWidth, barHeight, [barWidth / 2, barWidth / 2, 0, 0]);
                ctx.fill();

                // Draw bright cap on top of active bars
                if (normalized > 0.05) {
                    ctx.fillStyle = primaryColor;
                    ctx.beginPath();
                    ctx.roundRect(x, y, barWidth, Math.min(3, barHeight), [barWidth / 2, barWidth / 2, 0, 0]);
                    ctx.fill();
                }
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

    // Parse highlighted HTML for display
    const codeContent = useMemo(() => {
        if (!highlightedHtml) {
            return <pre className="whitespace-pre-wrap text-sm font-mono">{code}</pre>;
        }

        const match = highlightedHtml.match(/<code[^>]*>([\s\S]*?)<\/code>/);
        if (!match) {
            return <pre className="whitespace-pre-wrap text-sm font-mono">{code}</pre>;
        }

        return <code className="text-sm font-mono" dangerouslySetInnerHTML={{ __html: match[1] }} />;
    }, [highlightedHtml, code]);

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
                <div className="whitespace-pre-wrap break-all">{codeContent}</div>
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
