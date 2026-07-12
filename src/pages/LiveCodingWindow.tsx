import { useState, useEffect, useCallback, useRef } from 'react';
import { Button } from '@/components/ui/button';
import { Slider } from '@/components/ui/slider';
import { Tooltip, TooltipContent, TooltipProvider, TooltipTrigger } from '@/components/ui/tooltip';
import { PlayIcon, SquareIcon, Share2Icon, HelpCircleIcon, Loader2Icon, MinusIcon, PlusIcon } from 'lucide-react';
import { useI18n, useTheme } from '@/hooks';
import { useLiveCoding } from '@/hooks/useLiveCoding';
import { WindowControls } from '@/components/WindowControls';
import { usePlatformContext } from '@/contexts/usePlatformContext';
import { LiveCodingEditor, type LiveCodingEditorRef } from '@/components/livecoding/LiveCodingEditor';
import { LiveCodingVisualization } from '@/components/livecoding/LiveCodingVisualization';
import { LiveCodingHelp } from '@/components/livecoding/LiveCodingHelp';
import { LiveCodingConsole } from '@/components/livecoding/LiveCodingConsole';
import { defaultCode, getActiveLocationIds } from '@/lib/strudel';
import { cn } from '@/lib/utils';

// The push sent around window creation races against React mounting, and the
// tree can remount while providers settle (StrictMode double-runs effects too),
// so pull the handed-off code exactly once per page load and let every mount
// consume the same cached result.
const pendingCodePromise: Promise<string | null> = window.liveCodingWindow?.getPendingCode?.().catch(() => null) ?? Promise.resolve(null);

export function LiveCodingWindow() {
    const { t } = useI18n();
    const { effectiveTheme } = useTheme();
    const { isMac } = usePlatformContext();
    const [showHelp, setShowHelp] = useState(false);
    const editorRef = useRef<LiveCodingEditorRef | null>(null);
    const highlightFrameRef = useRef<number | null>(null);

    const { isPlaying, isReady, isLoading, error, code, bpm, audioData, miniLocations, setCode, evaluate, play, toggle, setBpm } = useLiveCoding({
        initialCode: defaultCode,
        autoPlay: false,
        bpm: 120,
    });

    // Listen for code received from main window
    useEffect(() => {
        const handleCodeReceived = (event: CustomEvent<string>) => {
            const receivedCode = event.detail;
            setCode(receivedCode);
            if (editorRef.current) {
                editorRef.current.setValue(receivedCode);
            }
        };

        window.addEventListener('livecoding-code-received', handleCodeReceived as EventListener);

        let cancelled = false;
        pendingCodePromise.then(pendingCode => {
            if (cancelled || !pendingCode) return;
            setCode(pendingCode);
            if (editorRef.current) {
                editorRef.current.setValue(pendingCode);
            }
        });

        // Also listen via IPC
        if (window.liveCodingWindow?.onCodeReceived) {
            const unsubscribe = window.liveCodingWindow.onCodeReceived((receivedCode: string) => {
                setCode(receivedCode);
                if (editorRef.current) {
                    editorRef.current.setValue(receivedCode);
                }
            });
            return () => {
                cancelled = true;
                window.removeEventListener('livecoding-code-received', handleCodeReceived as EventListener);
                unsubscribe();
            };
        }

        return () => {
            cancelled = true;
            window.removeEventListener('livecoding-code-received', handleCodeReceived as EventListener);
        };
    }, [setCode]);

    const handleCodeChange = useCallback(
        (newCode: string) => {
            setCode(newCode);
        },
        [setCode]
    );

    // Sync miniLocations to editor when they change
    useEffect(() => {
        if (editorRef.current && miniLocations.length > 0) {
            editorRef.current.setMiniLocations(miniLocations);
        }
    }, [miniLocations]);

    const handleEvaluate = useCallback(async () => {
        await evaluate();
        if (!isPlaying) {
            await play();
        }
    }, [evaluate, isPlaying, play]);

    // Real-time code highlighting during playback
    useEffect(() => {
        if (!isPlaying) {
            // Clear highlights when not playing
            if (editorRef.current) {
                editorRef.current.setActiveLocations(new Set());
            }
            if (highlightFrameRef.current) {
                cancelAnimationFrame(highlightFrameRef.current);
                highlightFrameRef.current = null;
            }
            return;
        }

        const updateHighlights = () => {
            if (!isPlaying) return;

            const activeIds = getActiveLocationIds();
            if (editorRef.current) {
                editorRef.current.setActiveLocations(activeIds);
            }

            highlightFrameRef.current = requestAnimationFrame(updateHighlights);
        };

        highlightFrameRef.current = requestAnimationFrame(updateHighlights);

        return () => {
            if (highlightFrameRef.current) {
                cancelAnimationFrame(highlightFrameRef.current);
                highlightFrameRef.current = null;
            }
        };
    }, [isPlaying]);

    const handleShareToChat = useCallback(() => {
        if (window.liveCodingWindow?.sendToChat) {
            const currentCode = editorRef.current?.getValue() || code;
            window.liveCodingWindow.sendToChat(currentCode);
        }
    }, [code]);

    const handleBpmChange = useCallback(
        (value: number[]) => {
            setBpm(value[0]);
        },
        [setBpm]
    );

    const adjustBpm = useCallback(
        (delta: number) => {
            setBpm(Math.max(20, Math.min(300, bpm + delta)));
        },
        [bpm, setBpm]
    );

    return (
        <div className={cn('flex flex-col h-screen bg-background', effectiveTheme === 'dark' ? 'dark' : '')}>
            {/* Title Bar */}
            <div
                className="flex items-center justify-between px-4 py-2 border-b bg-card/50 backdrop-blur-sm"
                style={{ WebkitAppRegion: 'drag' } as React.CSSProperties}
            >
                {/* Window controls on left for Mac, empty space on other platforms */}
                <div style={{ WebkitAppRegion: 'no-drag' } as React.CSSProperties}>{isMac ? <WindowControls /> : <div className="w-20" />}</div>
                {/* Title centered */}
                <div className="flex items-center gap-2">
                    <div className={cn('w-2 h-2 rounded-full', isPlaying ? 'bg-accent animate-pulse' : error ? 'bg-destructive' : 'bg-muted-foreground/50')} />
                    <span className="text-sm font-medium">{t('liveCoding.title', 'Live Coding')}</span>
                </div>
                {/* Window controls on right for non-Mac, invisible placeholder for Mac */}
                <div style={{ WebkitAppRegion: 'no-drag' } as React.CSSProperties}>
                    {isMac ? (
                        <div className="opacity-0 pointer-events-none">
                            <WindowControls />
                        </div>
                    ) : (
                        <WindowControls />
                    )}
                </div>
            </div>

            {/* Transport Controls */}
            <div className="flex items-center gap-4 px-4 py-3 border-b bg-muted/30">
                {/* Play/Stop */}
                <div className="flex items-center gap-2" style={{ WebkitAppRegion: 'no-drag' } as React.CSSProperties}>
                    <TooltipProvider delayDuration={300}>
                        <Tooltip>
                            <TooltipTrigger asChild>
                                <Button
                                    variant={isPlaying ? 'default' : 'outline'}
                                    size="icon"
                                    className={cn('h-10 w-10 rounded-full transition-all', isPlaying && 'bg-accent hover:bg-accent/90 text-accent-foreground')}
                                    onClick={toggle}
                                    disabled={!isReady || isLoading}
                                >
                                    {isLoading ? (
                                        <Loader2Icon className="h-5 w-5 animate-spin" />
                                    ) : isPlaying ? (
                                        <SquareIcon className="h-4 w-4" />
                                    ) : (
                                        <PlayIcon className="h-5 w-5 ml-0.5" />
                                    )}
                                </Button>
                            </TooltipTrigger>
                            <TooltipContent side="bottom">
                                <p>{isPlaying ? t('liveCoding.stop', 'Stop') : t('liveCoding.play', 'Play')}</p>
                            </TooltipContent>
                        </Tooltip>
                    </TooltipProvider>
                </div>

                {/* BPM Control */}
                <div className="flex items-center gap-2 px-3 py-1 rounded-lg bg-background/50" style={{ WebkitAppRegion: 'no-drag' } as React.CSSProperties}>
                    <span className="text-xs text-muted-foreground w-8">{t('liveCoding.bpm', 'BPM')}</span>
                    <Button variant="ghost" size="icon" className="h-6 w-6" onClick={() => adjustBpm(-5)}>
                        <MinusIcon className="h-3 w-3" />
                    </Button>
                    <Slider value={[bpm]} onValueChange={handleBpmChange} min={20} max={300} step={1} className="w-24" />
                    <Button variant="ghost" size="icon" className="h-6 w-6" onClick={() => adjustBpm(5)}>
                        <PlusIcon className="h-3 w-3" />
                    </Button>
                    <span className="text-sm font-mono w-8 text-center">{bpm}</span>
                </div>

                <div className="flex-1" />

                {/* Actions */}
                <div className="flex items-center gap-2" style={{ WebkitAppRegion: 'no-drag' } as React.CSSProperties}>
                    <TooltipProvider delayDuration={300}>
                        <Tooltip>
                            <TooltipTrigger asChild>
                                <Button variant="ghost" size="icon" onClick={() => setShowHelp(true)}>
                                    <HelpCircleIcon className="h-4 w-4" />
                                </Button>
                            </TooltipTrigger>
                            <TooltipContent side="bottom">
                                <p>{t('liveCoding.help', 'Help')}</p>
                            </TooltipContent>
                        </Tooltip>
                    </TooltipProvider>
                </div>
            </div>

            {/* Main Content */}
            <div className="flex-1 flex flex-col overflow-hidden">
                {/* Code Editor */}
                <div className="flex-1 overflow-hidden">
                    <LiveCodingEditor ref={editorRef} value={code} onChange={handleCodeChange} onEvaluate={handleEvaluate} />
                </div>

                {/* Visualization */}
                <div className="h-24 border-t bg-background/50">
                    <LiveCodingVisualization audioData={audioData} isPlaying={isPlaying} />
                </div>

                {/* Console/Error Display */}
                <LiveCodingConsole error={error} isPlaying={isPlaying} />

                {/* Bottom Bar */}
                <div className="flex items-center justify-between px-4 py-2 border-t bg-muted/30">
                    <div className="flex items-center gap-2">
                        {isReady ? (
                            <span className="text-xs text-muted-foreground flex items-center gap-1">
                                <span className="w-1.5 h-1.5 rounded-full bg-green-500" />
                                {t('liveCoding.ready', 'Ready')}
                            </span>
                        ) : (
                            <span className="text-xs text-muted-foreground flex items-center gap-1">
                                <Loader2Icon className="h-3 w-3 animate-spin" />
                                {t('liveCoding.initializing', 'Initializing...')}
                            </span>
                        )}
                    </div>
                    <TooltipProvider delayDuration={300}>
                        <Tooltip>
                            <TooltipTrigger asChild>
                                <Button variant="outline" size="sm" onClick={handleShareToChat} className="gap-2">
                                    <Share2Icon className="h-3 w-3" />
                                    {t('liveCoding.shareToChat', 'Share to Chat')}
                                </Button>
                            </TooltipTrigger>
                            <TooltipContent side="top">
                                <p>{t('liveCoding.shareToChat', 'Share to Chat')}</p>
                            </TooltipContent>
                        </Tooltip>
                    </TooltipProvider>
                </div>
            </div>

            {/* Help Dialog */}
            <LiveCodingHelp open={showHelp} onOpenChange={setShowHelp} />
        </div>
    );
}
