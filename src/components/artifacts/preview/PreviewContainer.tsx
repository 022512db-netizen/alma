import { memo, useState, useCallback, useRef, useEffect } from 'react';
import { Play, Square, RefreshCw, ExternalLink, Loader2, AlertCircle, Download, FileCode, Check } from 'lucide-react';
import { cn } from '@/lib/utils';
import { useArtifactWorkspaceContext } from '@/contexts/useArtifactWorkspaceContext';
import { Button } from '@/components/ui/button';
import { ScrollArea } from '@/components/ui/scroll-area';
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover';
import { Command, CommandEmpty, CommandGroup, CommandInput, CommandItem, CommandList } from '@/components/ui/command';

// Keys that should be prevented from scrolling when preview is running (for games etc.)
const GAME_KEYS = new Set(['ArrowUp', 'ArrowDown', 'ArrowLeft', 'ArrowRight', ' ']);

export const PreviewContainer = memo(function PreviewContainer() {
    const { previewServer, startPreview, stopPreview, workspaceId, getHtmlFiles, fileTree } = useArtifactWorkspaceContext();
    const iframeRef = useRef<HTMLIFrameElement>(null);
    const logEndRef = useRef<HTMLDivElement>(null);
    const [iframeKey, setIframeKey] = useState(0);
    const [htmlFiles, setHtmlFiles] = useState<string[]>([]);
    const [showFileSelector, setShowFileSelector] = useState(false);
    const [selectedHtmlFile, setSelectedHtmlFile] = useState<string | null>(null);

    const isRunning = previewServer?.status === 'running';
    const isStarting = previewServer?.status === 'starting';
    const isInstalling = previewServer?.status === 'installing';
    const hasError = previewServer?.status === 'error';
    const previewUrl = previewServer?.url;
    const logOutput = previewServer?.logOutput;

    // Check if index.html exists at root
    const hasRootIndexHtml = fileTree.some(node => node.name === 'index.html' && node.type === 'file');

    // Handle start preview with file selection logic
    const handleStartPreview = useCallback(async () => {
        // If index.html exists at root and no file is selected, start directly
        if (hasRootIndexHtml && !selectedHtmlFile) {
            startPreview();
            return;
        }

        // If file is already selected, start with that file
        if (selectedHtmlFile) {
            startPreview(selectedHtmlFile);
            return;
        }

        // Need to check available HTML files
        const files = await getHtmlFiles();
        setHtmlFiles(files);

        // If no HTML files found, show error
        if (files.length === 0) {
            startPreview(); // This will show the backend error
            return;
        }

        // If only one HTML file, use it directly
        if (files.length === 1) {
            startPreview(files[0]);
            return;
        }

        // Multiple HTML files - show selector
        setShowFileSelector(true);
    }, [hasRootIndexHtml, selectedHtmlFile, getHtmlFiles, startPreview]);

    // Handle file selection
    const handleSelectFile = useCallback(
        (file: string) => {
            setSelectedHtmlFile(file);
            setShowFileSelector(false);
            startPreview(file);
        },
        [startPreview]
    );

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

    // Auto-scroll log output
    useEffect(() => {
        if (logEndRef.current && logOutput) {
            logEndRef.current.scrollIntoView({ behavior: 'smooth' });
        }
    }, [logOutput]);

    // Prevent arrow keys from scrolling parent page when preview is running
    // Note: For iframe internal scrolling, the server injects an anti-scroll script into HTML
    useEffect(() => {
        if (!isRunning || !previewUrl) return;

        const handleKeyDown = (e: KeyboardEvent) => {
            if (GAME_KEYS.has(e.key) && !e.ctrlKey && !e.metaKey && !e.altKey) {
                const target = e.target as HTMLElement;
                if (target.tagName === 'INPUT' || target.tagName === 'TEXTAREA' || target.isContentEditable) {
                    return;
                }
                e.preventDefault();
            }
        };

        window.addEventListener('keydown', handleKeyDown, { capture: true });
        return () => window.removeEventListener('keydown', handleKeyDown, { capture: true });
    }, [isRunning, previewUrl]);

    return (
        <div className="h-full flex flex-col">
            {/* Preview toolbar */}
            <div className="flex items-center justify-between px-2 py-1.5 border-b border-border bg-muted/30">
                <div className="flex items-center gap-2">
                    {!isRunning && !isStarting && !isInstalling ? (
                        <Popover open={showFileSelector} onOpenChange={setShowFileSelector}>
                            <PopoverTrigger asChild>
                                <Button variant="ghost" size="sm" className="h-6 text-xs" onClick={handleStartPreview} disabled={!workspaceId}>
                                    <Play className="size-3 mr-1" />
                                    Start Preview
                                    {selectedHtmlFile && (
                                        <>
                                            <span className="mx-1 text-muted-foreground">·</span>
                                            <span className="text-muted-foreground truncate max-w-[100px]">{selectedHtmlFile}</span>
                                        </>
                                    )}
                                </Button>
                            </PopoverTrigger>
                            <PopoverContent className="w-64 p-0" align="start">
                                <Command>
                                    <CommandInput placeholder="Search HTML files..." />
                                    <CommandList>
                                        <CommandEmpty>No HTML files found</CommandEmpty>
                                        <CommandGroup heading="Select entry file">
                                            {htmlFiles.map(file => (
                                                <CommandItem key={file} value={file} onSelect={() => handleSelectFile(file)}>
                                                    <FileCode className="mr-2 size-4" />
                                                    <span className="truncate">{file}</span>
                                                    {selectedHtmlFile === file && <Check className="ml-auto size-4" />}
                                                </CommandItem>
                                            ))}
                                        </CommandGroup>
                                    </CommandList>
                                </Command>
                            </PopoverContent>
                        </Popover>
                    ) : isInstalling ? (
                        <span className="flex items-center gap-1 text-xs text-muted-foreground px-2">
                            <Download className="size-3 animate-pulse" />
                            Installing dependencies...
                        </span>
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
                        <Button variant="outline" size="sm" onClick={handleStartPreview}>
                            <RefreshCw className="size-3 mr-1" />
                            Retry
                        </Button>
                    </div>
                ) : isInstalling || isStarting ? (
                    <div className="h-full flex flex-col">
                        <div className="flex items-center gap-2 px-3 py-2 border-b border-border">
                            {isInstalling ? (
                                <>
                                    <Download className="size-4 animate-pulse text-primary" />
                                    <span className="text-sm font-medium">Installing dependencies...</span>
                                </>
                            ) : (
                                <>
                                    <Loader2 className="size-4 animate-spin text-primary" />
                                    <span className="text-sm font-medium">Starting server...</span>
                                </>
                            )}
                        </div>
                        <ScrollArea className="flex-1 bg-muted/30">
                            <pre className="p-3 text-xs font-mono whitespace-pre-wrap text-muted-foreground">
                                {logOutput || (isInstalling ? 'Preparing to install...' : 'Initializing...')}
                                <div ref={logEndRef} />
                            </pre>
                        </ScrollArea>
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
                        <Button variant="outline" size="sm" onClick={handleStartPreview} disabled={!workspaceId}>
                            <Play className="size-3 mr-1" />
                            Start Preview
                        </Button>
                    </div>
                )}
            </div>
        </div>
    );
});
