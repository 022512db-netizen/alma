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

    // Spectrum visualization
    useEffect(() => {
        const canvas = canvasRef.current;
        if (!canvas || !isPlaying) {
            if (animationFrameRef.current) {
                cancelAnimationFrame(animationFrameRef.current);
                animationFrameRef.current = null;
            }
            // Clear canvas when not playing
            if (canvas) {
                const ctx = canvas.getContext('2d');
                if (ctx) {
                    ctx.clearRect(0, 0, canvas.width, canvas.height);
                }
            }
            return;
        }

        const ctx = canvas.getContext('2d');
        if (!ctx) return;

        const draw = () => {
            if (!isPlaying) return;

            const width = canvas.width;
            const height = canvas.height;
            const barCount = 32;
            const barWidth = width / barCount - 1;
            const barGap = 1;

            ctx.clearRect(0, 0, width, height);

            // Draw bars
            // Audio data is Float32Array with dB values (typically -100 to 0)
            const minDb = -80; // minimum visible dB level
            const maxDb = -10; // maximum dB level (sounds rarely hit 0)

            for (let i = 0; i < barCount; i++) {
                const dataIndex = Math.floor((i / barCount) * audioData.length);
                const dbValue = audioData[dataIndex] ?? -100;

                // Normalize dB to 0-1 range
                const normalized = Math.max(0, Math.min(1, (dbValue - minDb) / (maxDb - minDb)));
                const barHeight = Math.max(1, normalized * height); // minimum 1px height when active

                const x = i * (barWidth + barGap);
                const y = height - barHeight;

                // Gradient color based on height
                const hue = isDark ? 120 : 130; // Green hue
                const lightness = isDark ? 50 + normalized * 20 : 40 + normalized * 20;
                ctx.fillStyle = `hsl(${hue}, 60%, ${lightness}%)`;

                // Draw rounded bar
                const radius = Math.min(barWidth / 2, 2);
                ctx.beginPath();
                ctx.roundRect(x, y, barWidth, barHeight, [radius, radius, 0, 0]);
                ctx.fill();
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
                <div className="flex-1 h-8 rounded overflow-hidden bg-background/50">
                    <canvas ref={canvasRef} className="w-full h-full" width={200} height={32} style={{ imageRendering: 'pixelated' }} />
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
