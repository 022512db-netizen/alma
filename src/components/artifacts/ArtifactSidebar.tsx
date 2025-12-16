import { memo, useCallback, useRef, useEffect } from 'react';
import { X, FolderTree, Terminal, Globe, GripVertical } from 'lucide-react';
import { cn } from '@/lib/utils';
import { useArtifactWorkspaceContext } from '@/contexts/useArtifactWorkspaceContext';
import { FileExplorer } from './files/FileExplorer';
import { FilePreview } from './files/FilePreview';
import { TerminalContainer } from './terminal/TerminalContainer';
import { PreviewContainer } from './preview/PreviewContainer';
import { Button } from '@/components/ui/button';
import { ARTIFACT_PANEL_DEFAULTS } from '@/types/artifact';

const tabs = [
    { id: 'files' as const, label: 'Files', icon: FolderTree },
    { id: 'terminal' as const, label: 'Terminal', icon: Terminal },
    { id: 'preview' as const, label: 'Preview', icon: Globe },
];

export const ArtifactSidebar = memo(function ArtifactSidebar() {
    const { isOpen, setIsOpen, width, setWidth, isResizing, setIsResizing, activeTab, setActiveTab, isArtifactModeEnabled, selectedFilePath } =
        useArtifactWorkspaceContext();

    const resizeRef = useRef<HTMLDivElement>(null);

    // Handle resize
    const handleMouseDown = useCallback(
        (e: React.MouseEvent) => {
            e.preventDefault();
            setIsResizing(true);
        },
        [setIsResizing]
    );

    useEffect(() => {
        if (!isResizing) return;

        const handleMouseMove = (e: MouseEvent) => {
            const newWidth = window.innerWidth - e.clientX;
            setWidth(newWidth);
        };

        const handleMouseUp = () => {
            setIsResizing(false);
        };

        document.addEventListener('mousemove', handleMouseMove);
        document.addEventListener('mouseup', handleMouseUp);

        return () => {
            document.removeEventListener('mousemove', handleMouseMove);
            document.removeEventListener('mouseup', handleMouseUp);
        };
    }, [isResizing, setIsResizing, setWidth]);

    if (!isArtifactModeEnabled) {
        return null;
    }

    // Show collapsed toggle button when sidebar is closed
    if (!isOpen) {
        return (
            <div className="flex-shrink-0 border-l border-border bg-background">
                <div className="h-10 flex items-center justify-center border-b border-border">
                    <Button variant="ghost" size="sm" className="h-7 px-2" onClick={() => setIsOpen(true)} title="Open Artifact Sidebar">
                        <FolderTree className="size-4" />
                    </Button>
                </div>
            </div>
        );
    }

    return (
        <div
            className={cn('flex-shrink-0 border-l border-border bg-background relative', 'transition-[width] duration-200', isResizing && 'select-none')}
            style={{
                width,
                minWidth: ARTIFACT_PANEL_DEFAULTS.minWidth,
                maxWidth: ARTIFACT_PANEL_DEFAULTS.maxWidth,
            }}
        >
            {/* Resize handle */}
            <div
                ref={resizeRef}
                className={cn('absolute left-0 top-0 bottom-0 w-1 cursor-col-resize z-10', 'hover:bg-primary/20', isResizing && 'bg-primary/30')}
                onMouseDown={handleMouseDown}
            >
                <div className="absolute left-0 top-1/2 -translate-y-1/2 -translate-x-1/2 p-0.5 rounded bg-muted opacity-0 hover:opacity-100 transition-opacity">
                    <GripVertical className="size-3 text-muted-foreground" />
                </div>
            </div>

            {/* Header with tabs */}
            <div className="flex items-center justify-between border-b border-border px-2 h-10">
                <div className="flex items-center gap-1">
                    {tabs.map(tab => {
                        const Icon = tab.icon;
                        return (
                            <Button
                                key={tab.id}
                                variant={activeTab === tab.id ? 'secondary' : 'ghost'}
                                size="sm"
                                className="h-7 px-2 text-xs"
                                onClick={() => setActiveTab(tab.id)}
                            >
                                <Icon className="size-3.5 mr-1" />
                                {tab.label}
                            </Button>
                        );
                    })}
                </div>
                <Button variant="ghost" size="sm" className="h-7 w-7 p-0" onClick={() => setIsOpen(false)}>
                    <X className="size-4" />
                </Button>
            </div>

            {/* Content area */}
            <div className="flex-1 h-[calc(100%-40px)] overflow-hidden">
                {activeTab === 'files' && (
                    <div className="h-full flex">
                        <div className="w-[200px] border-r border-border overflow-auto">
                            <FileExplorer />
                        </div>
                        <div className="flex-1 overflow-hidden">
                            {selectedFilePath ? (
                                <FilePreview />
                            ) : (
                                <div className="h-full flex items-center justify-center text-muted-foreground text-sm">Select a file to preview</div>
                            )}
                        </div>
                    </div>
                )}

                {activeTab === 'terminal' && <TerminalContainer />}

                {activeTab === 'preview' && <PreviewContainer />}
            </div>
        </div>
    );
});
