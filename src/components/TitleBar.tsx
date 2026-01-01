import React, { useState, useEffect } from 'react';
import { Minus, X, Maximize2, Square, EyeOff, FolderOpen } from 'lucide-react';
import { cn } from '@/lib/utils';
import { useI18n } from '@/hooks';
import { Tooltip, TooltipContent, TooltipProvider, TooltipTrigger } from '@/components/ui/tooltip';

declare global {
    interface Window {
        windowControls: {
            minimize: () => Promise<void>;
            maximize: () => Promise<boolean>;
            close: () => Promise<void>;
            isMaximized: () => Promise<boolean>;
            isFocused: () => Promise<boolean>;
            onFocusChange: (callback: (focused: boolean) => void) => () => void;
        };
        platform: {
            get: () => Promise<string>;
        };
    }
}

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
    showBottomShadow?: boolean;
    sidebarCollapsed?: boolean;
}

export function TitleBar({ chatThreadInfo, showBottomShadow = false, sidebarCollapsed = false }: TitleBarProps) {
    const { t } = useI18n();
    const [platform, setPlatform] = useState<'darwin' | 'win32' | 'linux'>('win32');
    const [isMaximized, setIsMaximized] = useState(false);

    useEffect(() => {
        const initializePlatform = async () => {
            if (window.platform) {
                const platformName = await window.platform.get();
                setPlatform(platformName as 'darwin' | 'win32' | 'linux');
            }
            if (window.windowControls) {
                setIsMaximized(await window.windowControls.isMaximized());
            }
        };

        initializePlatform();

        // Poll for maximize state changes (for Linux where we use custom buttons)
        const interval = setInterval(async () => {
            if (window.windowControls) {
                setIsMaximized(await window.windowControls.isMaximized());
            }
        }, 1000);

        return () => clearInterval(interval);
    }, []);

    const isMac = platform === 'darwin';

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
        if (chatThreadInfo?.workspacePath && window.systemFile?.openExternal) {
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
                            <h1
                                className={cn(
                                    'text-sm font-medium text-foreground truncate max-w-[200px] transition-all duration-500 ease-out',
                                    sidebarCollapsed ? 'opacity-100 translate-y-0' : 'opacity-0 translate-y-1 pointer-events-none h-0'
                                )}
                            >
                                {chatThreadInfo.title}
                            </h1>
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
                                <h1
                                    className={cn(
                                        'text-sm font-medium text-foreground truncate transition-all duration-500 ease-out',
                                        sidebarCollapsed ? 'opacity-100 translate-y-0' : 'opacity-0 translate-y-1 pointer-events-none h-0'
                                    )}
                                >
                                    {chatThreadInfo.title}
                                </h1>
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
                            className="flex items-center justify-center w-11 h-10 hover:bg-muted/60 transition-colors rounded-md"
                            title={t('titlebar.minimize')}
                        >
                            <Minus size={15} className="text-muted-foreground" />
                        </button>

                        <button
                            onClick={handleMaximize}
                            className="flex items-center justify-center w-11 h-10 hover:bg-muted/60 transition-colors rounded-md"
                            title={isMaximized ? t('titlebar.restore') : t('titlebar.maximize')}
                        >
                            {isMaximized ? <Square size={12} className="text-muted-foreground" /> : <Maximize2 size={13} className="text-muted-foreground" />}
                        </button>

                        <button
                            onClick={handleClose}
                            className="flex items-center justify-center w-11 h-10 hover:bg-destructive hover:text-destructive-foreground transition-colors rounded-md"
                            title={t('titlebar.close')}
                        >
                            <X size={15} />
                        </button>
                    </div>
                </>
            )}
        </div>
    );
}
