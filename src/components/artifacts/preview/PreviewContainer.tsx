import { memo, useState, useCallback, useRef, useEffect } from 'react';
import { Play, Square, RefreshCw, ExternalLink, Loader2, AlertCircle } from 'lucide-react';
import { cn } from '@/lib/utils';
import { useArtifactWorkspaceContext } from '@/contexts/useArtifactWorkspaceContext';
import { Button } from '@/components/ui/button';

export const PreviewContainer = memo(function PreviewContainer() {
    const { previewServer, startPreview, stopPreview, workspaceId } = useArtifactWorkspaceContext();
    const iframeRef = useRef<HTMLIFrameElement>(null);
    const [iframeKey, setIframeKey] = useState(0);

    const isRunning = previewServer?.status === 'running';
    const isStarting = previewServer?.status === 'starting';
    const hasError = previewServer?.status === 'error';
    const previewUrl = previewServer?.url;

    const handleRefresh = useCallback(() => {
        setIframeKey(prev => prev + 1);
    }, []);

    const handleOpenExternal = useCallback(() => {
        if (previewUrl) {
            window.open(previewUrl, '_blank');
        }
    }, [previewUrl]);

    // Auto-refresh iframe when preview becomes ready
    useEffect(() => {
        if (isRunning && previewUrl) {
            setIframeKey(prev => prev + 1);
        }
    }, [isRunning, previewUrl]);

    return (
        <div className="h-full flex flex-col">
            {/* Preview toolbar */}
            <div className="flex items-center justify-between px-2 py-1.5 border-b border-border bg-muted/30">
                <div className="flex items-center gap-2">
                    {!isRunning && !isStarting ? (
                        <Button variant="ghost" size="sm" className="h-6 text-xs" onClick={startPreview} disabled={!workspaceId}>
                            <Play className="size-3 mr-1" />
                            Start Preview
                        </Button>
                    ) : isStarting ? (
                        <span className="flex items-center gap-1 text-xs text-muted-foreground px-2">
                            <Loader2 className="size-3 animate-spin" />
                            Starting server...
                        </span>
                    ) : (
                        <>
                            <Button variant="ghost" size="sm" className="h-6 text-xs text-destructive" onClick={stopPreview}>
                                <Square className="size-3 mr-1" />
                                Stop
                            </Button>
                            {previewServer?.projectType && (
                                <span className="text-xs text-muted-foreground bg-muted px-1.5 py-0.5 rounded">{previewServer.projectType}</span>
                            )}
                        </>
                    )}
                </div>

                {isRunning && previewUrl && (
                    <div className="flex items-center gap-1">
                        <span className="text-xs text-muted-foreground truncate max-w-[150px]">{previewUrl}</span>
                        <Button variant="ghost" size="sm" className="h-6 w-6 p-0" onClick={handleRefresh} title="Refresh">
                            <RefreshCw className="size-3" />
                        </Button>
                        <Button variant="ghost" size="sm" className="h-6 w-6 p-0" onClick={handleOpenExternal} title="Open in Browser">
                            <ExternalLink className="size-3" />
                        </Button>
                    </div>
                )}
            </div>

            {/* Preview area */}
            <div className={cn('flex-1 relative overflow-hidden', isRunning && previewUrl ? 'bg-white' : 'bg-background')}>
                {isRunning && previewUrl ? (
                    <iframe
                        key={iframeKey}
                        ref={iframeRef}
                        src={previewUrl}
                        className="w-full h-full border-0"
                        title="Preview"
                        sandbox="allow-scripts allow-same-origin allow-forms allow-popups allow-modals"
                    />
                ) : hasError ? (
                    <div className="h-full flex flex-col items-center justify-center text-center p-4">
                        <AlertCircle className="size-10 text-destructive mb-3" />
                        <p className="text-sm font-medium text-destructive mb-1">Failed to start preview server</p>
                        <p className="text-xs text-muted-foreground mb-3 max-w-[250px]">{previewServer?.lastError || 'An unknown error occurred'}</p>
                        <Button variant="outline" size="sm" onClick={startPreview}>
                            <RefreshCw className="size-3 mr-1" />
                            Retry
                        </Button>
                    </div>
                ) : isStarting ? (
                    <div className="h-full flex flex-col items-center justify-center text-muted-foreground">
                        <Loader2 className="size-8 animate-spin mb-3" />
                        <p className="text-sm">Starting preview server...</p>
                        <p className="text-xs mt-1">This may take a moment</p>
                    </div>
                ) : (
                    <div className="h-full flex flex-col items-center justify-center text-muted-foreground">
                        <div
                            className={cn(
                                'size-16 rounded-xl bg-muted/50 flex items-center justify-center mb-3',
                                'border-2 border-dashed border-muted-foreground/20'
                            )}
                        >
                            <Play className="size-6 opacity-50" />
                        </div>
                        <p className="text-sm mb-1">No preview running</p>
                        <p className="text-xs text-muted-foreground/60 mb-3 max-w-[200px] text-center">Start a preview server to see your project live</p>
                        <Button variant="outline" size="sm" onClick={startPreview} disabled={!workspaceId}>
                            <Play className="size-3 mr-1" />
                            Start Preview
                        </Button>
                    </div>
                )}
            </div>
        </div>
    );
});
