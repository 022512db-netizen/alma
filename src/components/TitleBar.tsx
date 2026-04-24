import React, { useState, useEffect } from 'react';
import { Minus, X, Maximize2, Square, EyeOff, FolderOpen } from 'lucide-react';
import { cn } from '@/lib/utils';
import { useI18n } from '@/hooks';
import { Tooltip, TooltipContent, TooltipProvider, TooltipTrigger } from '@/components/ui/tooltip';
import { usePlatformContext } from '@/contexts/usePlatformContext';
import { ThreadTitle } from '@/components/ThreadTitle';

interface ChatThreadInfo {
    title: string;
    messageCount: number;
    selectedModel?: string;
    isLoading: boolean;
    isIncognito?: boolean;
    workspaceName?: string | null;
    workspacePath?: string | null;
}

interface TitleBarProps {
    chatThreadInfo?: ChatThreadInfo;
    isGeneratingTitle?: boolean;
    newTitle?: string;
    onTitleAnimationComplete?: () => void;
    showBottomShadow?: boolean;
    sidebarCollapsed?: boolean;
}

export function TitleBar({
    chatThreadInfo,
    isGeneratingTitle = false,
    newTitle,
    onTitleAnimationComplete,
    showBottomShadow = false,
    sidebarCollapsed = false,
}: TitleBarProps) {
    const { t } = useI18n();
    const { isMac } = usePlatformContext();
    const [isMaximized, setIsMaximized] = useState(false);

    useEffect(() => {
        const initializeWindow = async () => {
            if (window.windowControls) {
                setIsMaximized(await window.windowControls.isMaximized());
            }
        };

        initializeWindow();

        // Poll for maximize state changes (for Linux where we use custom buttons)
        const interval = setInterval(async () => {
            if (window.windowControls) {
                setIsMaximized(await window.windowControls.isMaximized());
            }
        }, 1000);

        return () => clearInterval(interval);
    }, []);

    const handleMinimize = async () => {
        if (window.windowControls) {
            await window.windowControls.minimize();
        }
    };

    const handleMaximize = async () => {
        if (window.windowControls) {
            const maximized = await window.windowControls.maximize();
            setIsMaximized(maximized);
        }
    };

    const handleClose = async () => {
        if (window.windowControls) {
            await window.windowControls.close();
        }
    };

    const handleOpenWorkspaceFolder = () => {
        if (!chatThreadInfo?.workspacePath) return;

        // Prefer revealing in Finder/Explorer to avoid issues where opening a directory URL
        // may not switch focus or may open the wrong handler on some platforms.
        if (window.systemFile?.showItemInFolder) {
            window.systemFile.showItemInFolder(chatThreadInfo.workspacePath);
            return;
        }

        if (window.systemFile?.openExternal) {
            window.systemFile.openExternal(`file://${chatThreadInfo.workspacePath}`);
        }
    };

    return (
        <div
            className={cn(
                'flex items-center h-12 select-none relative z-50 transition-shadow duration-200',
                isMac ? 'justify-center' : 'justify-between',
                showBottomShadow && 'shadow-[0_2px_8px_rgba(0,0,0,0.15)] border-b border-border/50'
            )}
            style={{ WebkitAppRegion: 'drag' } as React.CSSProperties}
        >
            {/* macOS style - title centered */}
            {isMac && (
                <div className="flex-1 flex items-center justify-center gap-4">
                    {chatThreadInfo ? (
                        <div className="text-center">
                            <div
                                className={cn(
                                    'max-w-[200px] transition-all duration-500 ease-out',
                                    sidebarCollapsed ? 'opacity-100 translate-y-0' : 'opacity-0 translate-y-1 pointer-events-none h-0'
                                )}
                            >
                                <ThreadTitle
                                    title={chatThreadInfo.title === 'New Chat' ? t('chat.newChat') : chatThreadInfo.title}
                                    isGenerating={isGeneratingTitle}
                                    newTitle={newTitle}
                                    onAnimationComplete={onTitleAnimationComplete}
                                    disableShimmer
                                />
                            </div>
                            <div className="text-xs text-muted-foreground flex items-center justify-center gap-1.5">
                                {chatThreadInfo.isIncognito && (
                                    <TooltipProvider>
                                        <Tooltip>
                                            <TooltipTrigger asChild>
                                                <div className="flex items-center justify-center" style={{ WebkitAppRegion: 'no-drag' } as React.CSSProperties}>
                                                    <EyeOff size={12} className="text-primary" />
                                                </div>
                                            </TooltipTrigger>
                                            <TooltipContent>
                                                <p>{t('chat.incognito.enabled')}</p>
                                            </TooltipContent>
                                        </Tooltip>
                                    </TooltipProvider>
                                )}
                                <span>
                                    {chatThreadInfo.messageCount} {t('chat.messages')}
                                </span>
                                {chatThreadInfo.workspaceName && (
                                    <>
                                        <span className="text-muted-foreground/50">·</span>
                                        <button
                                            className="flex items-center gap-1 text-muted-foreground/80 hover:text-foreground transition-colors"
                                            style={{ WebkitAppRegion: 'no-drag' } as React.CSSProperties}
                                            onClick={handleOpenWorkspaceFolder}
                                            title={chatThreadInfo.workspacePath || undefined}
                                        >
                                            <FolderOpen size={10} />
                                            <span className="max-w-[80px] truncate">{chatThreadInfo.workspaceName}</span>
                                        </button>
                                    </>
                                )}
                            </div>
                        </div>
                    ) : (
                        <div
                            className={cn(
                                'flex items-center gap-4 transition-all duration-500 ease-out',
                                sidebarCollapsed ? 'opacity-100 translate-y-0' : 'opacity-0 translate-y-1 pointer-events-none'
                            )}
                        >
                            <h1 className="text-sm font-medium text-foreground">{t('app.name')}</h1>
                        </div>
                    )}
                </div>
            )}

            {/* Windows/Linux style - title on left, controls on right */}
            {!isMac && (
                <>
                    <div className="flex items-center justify-center gap-4 flex-1 min-w-0">
                        {chatThreadInfo ? (
                            <div className="min-w-0">
                                <div
                                    className={cn(
                                        'min-w-0 transition-all duration-500 ease-out',
                                        sidebarCollapsed ? 'opacity-100 translate-y-0' : 'opacity-0 translate-y-1 pointer-events-none h-0'
                                    )}
                                >
                                    <ThreadTitle
                                        title={chatThreadInfo.title === 'New Chat' ? t('chat.newChat') : chatThreadInfo.title}
                                        isGenerating={isGeneratingTitle}
                                        newTitle={newTitle}
                                        onAnimationComplete={onTitleAnimationComplete}
                                        disableShimmer
                                    />
                                </div>
                                <div className="text-xs text-muted-foreground flex items-center gap-1.5">
                                    {chatThreadInfo.isIncognito && (
                                        <TooltipProvider>
                                            <Tooltip>
                                                <TooltipTrigger asChild>
                                                    <div
                                                        className="flex items-center justify-center"
                                                        style={{ WebkitAppRegion: 'no-drag' } as React.CSSProperties}
                                                    >
                                                        <EyeOff size={12} className="text-primary" />
                                                    </div>
                                                </TooltipTrigger>
                                                <TooltipContent>
                                                    <p>{t('chat.incognito.enabled')}</p>
                                                </TooltipContent>
                                            </Tooltip>
                                        </TooltipProvider>
                                    )}
                                    <span>
                                        {chatThreadInfo.messageCount} {t('chat.messages')}
                                    </span>
                                    {chatThreadInfo.workspaceName && (
                                        <>
                                            <span className="text-muted-foreground/50">·</span>
                                            <button
                                                className="flex items-center gap-1 text-muted-foreground/80 hover:text-foreground transition-colors"
                                                style={{ WebkitAppRegion: 'no-drag' } as React.CSSProperties}
                                                onClick={handleOpenWorkspaceFolder}
                                                title={chatThreadInfo.workspacePath || undefined}
                                            >
                                                <FolderOpen size={10} />
                                                <span className="max-w-[80px] truncate">{chatThreadInfo.workspaceName}</span>
                                            </button>
                                        </>
                                    )}
                                </div>
                            </div>
                        ) : (
                            <div
                                className={cn(
                                    'flex items-center gap-4 transition-all duration-500 ease-out',
                                    sidebarCollapsed ? 'opacity-100 translate-y-0' : 'opacity-0 translate-y-1 pointer-events-none'
                                )}
                            >
                                <h1 className="text-sm font-medium text-foreground">{t('app.name')}</h1>
                            </div>
                        )}
                    </div>

                    {/* Windows/Linux: show custom window controls */}
                    <div className="flex" style={{ WebkitAppRegion: 'no-drag' } as React.CSSProperties}>
                        <button
                            onClick={handleMinimize}
                            className="flex items-center justify-center w-9 h-8 hover:bg-muted/60 transition-colors rounded"
                            title={t('titlebar.minimize')}
                        >
                            <Minus size={14} className="text-muted-foreground" />
                        </button>

                        <button
                            onClick={handleMaximize}
                            className="flex items-center justify-center w-9 h-8 hover:bg-muted/60 transition-colors rounded"
                            title={isMaximized ? t('titlebar.restore') : t('titlebar.maximize')}
                        >
                            {isMaximized ? <Square size={11} className="text-muted-foreground" /> : <Maximize2 size={12} className="text-muted-foreground" />}
                        </button>

                        <button
                            onClick={handleClose}
                            className="flex items-center justify-center w-9 h-8 hover:bg-destructive hover:text-destructive-foreground transition-colors rounded"
                            title={t('titlebar.close')}
                        >
                            <X size={14} />
                        </button>
                    </div>
                </>
            )}
        </div>
    );
}
