import * as React from 'react';
import { useNavigate } from 'react-router-dom';
import { TitleBar } from '@/components/TitleBar';
import { Sidebar } from '@/components/Sidebar';
import { WindowControls } from '@/components/WindowControls';
import { Button } from '@/components/ui/button';
import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/ui/tooltip';
import { PanelLeftDashed, SquarePen } from 'lucide-react';
import { newChatThreadManager as chatThreadManager } from '@/lib/newChatThreads';
import { useI18n } from '@/lib/useI18n';
import { useSettings } from '@/components/SettingsProvider';
import { ModelWithProvider } from '@/lib/api';
import { keybindingManager } from '@/lib/keybindings';
import { getPlatformDefaultKeybindings } from '@/lib/settings';
import { useCallback, useEffect, useState } from 'react';

interface ChatThreadInfo {
    title: string;
    messageCount: number;
    selectedModel?: string;
    models: Array<ModelWithProvider>;
    isLoading: boolean;
    onModelChange?: (modelId: string) => void;
    onRefreshModels?: () => void;
}

interface LayoutProps {
    children: React.ReactNode;
    chatThreadInfo?: ChatThreadInfo;
    showBottomShadow?: boolean;
}

export function Layout({ children, chatThreadInfo, showBottomShadow = false }: LayoutProps) {
    const { t } = useI18n();
    const navigate = useNavigate();
    const { settings, updateSettings } = useSettings();
    const [sidebarCollapsed, setSidebarCollapsed] = useState(false);
    const [sidebarWidth, setSidebarWidth] = useState<number>(0);
    const [isResizing, setIsResizing] = useState(false);

    const toggleSidebar = () => setSidebarCollapsed(!sidebarCollapsed);

    // Update sidebar width when settings change
    useEffect(() => {
        if (settings?.ui?.sidebarWidth) {
            setSidebarWidth(settings?.ui?.sidebarWidth);
        }
    }, [settings?.ui?.sidebarWidth]);

    const handleSidebarWidthChange = (newWidth: number) => {
        setSidebarWidth(newWidth);
    };

    const handleSidebarResizingChange = (isResizing: boolean) => {
        setIsResizing(isResizing);
        // When resizing is complete, save the new width to settings
        if (settings && sidebarWidth && !isResizing && sidebarWidth !== settings.ui.sidebarWidth) {
            updateSettings({
                ui: {
                    ...settings.ui,
                    sidebarWidth: sidebarWidth,
                },
            });
        }
    };

    const handleWriteClick = useCallback(async () => {
        try {
            const emptyThread = await chatThreadManager.focusEmptyChat();
            if (emptyThread) {
                navigate(`/chat/${emptyThread.id}`);
            }
        } catch (error) {
            console.error(t('errors.failedToCreateThread'), error);
        }
    }, [navigate, t]);

    const [platform, setPlatform] = useState<'darwin' | 'win32' | 'linux'>('win32');

    useEffect(() => {
        const initializePlatform = async () => {
            if (window.platform) {
                const platformName = await window.platform.get();
                setPlatform(platformName as 'darwin' | 'win32' | 'linux');

                // Update default keybinding based on platform if it's still the generic default
                if (settings?.keybindings?.newChatThread && settings.keybindings.newChatThread === 'Ctrl+N') {
                    const platformDefaults = getPlatformDefaultKeybindings(platformName);
                    updateSettings({
                        keybindings: platformDefaults,
                    });
                }
            }
        };

        initializePlatform();
    }, [settings?.keybindings?.newChatThread, updateSettings]);

    // Setup keybindings
    useEffect(() => {
        // Initialize keybindings from settings
        keybindingManager.registerFromSettings();

        // Listen for new chat thread shortcut
        const handleNewChatThread = () => {
            handleWriteClick();
        };

        window.addEventListener('app:newChatThread', handleNewChatThread);

        return () => {
            window.removeEventListener('app:newChatThread', handleNewChatThread);
        };
    }, [handleWriteClick]);

    // Update keybindings when settings change
    useEffect(() => {
        keybindingManager.updateFromSettings();
    }, [settings?.keybindings]);

    const isMac = platform === 'darwin';

    return (
        <div className="h-screen bg-slate-100 dark:bg-slate-900 flex relative rounded-xl overflow-hidden">
            {/* Sidebar fixed positioning, does not occupy layout space */}
            <div className="absolute left-0 top-0 h-screen z-10" style={{ width: sidebarWidth }}>
                <Sidebar
                    collapsed={sidebarCollapsed}
                    onToggle={toggleSidebar}
                    width={sidebarWidth}
                    onWidthChange={handleSidebarWidthChange}
                    onResizingChange={handleSidebarResizingChange}
                    minWidth={200}
                    maxWidth={500}
                />
            </div>

            {/* Right area: titlebar above (without control buttons), content below */}
            <div className="flex-1 flex flex-col transition-all duration-500 ease-in-out" style={{ marginLeft: sidebarCollapsed ? 0 : sidebarWidth + 6 }}>
                <div className="overflow-hidden h-12 relative ml-2 mr-2">
                    <div className="absolute inset-0 -bottom-2">
                        <TitleBar chatThreadInfo={chatThreadInfo} showBottomShadow={showBottomShadow} />
                    </div>
                </div>
                <div className="flex-1 overflow-auto">{children}</div>
            </div>

            {/* Window controls fixed at top-left corner, highest z-level */}
            <div className="fixed top-1 left-2 h-12 flex items-center px-3 z-[100] pointer-events-none">
                <div className="pointer-events-auto" style={{ WebkitAppRegion: 'no-drag' } as React.CSSProperties}>
                    <WindowControls />
                </div>
            </div>

            {/* Independent collapse and compose buttons, can transition smoothly between two positions */}
            <div
                className={`fixed h-12 flex items-center gap-1 z-[100] pointer-events-none ${!isResizing ? 'transition-all duration-500 ease-in-out' : ''}`}
                style={{
                    top: '4px',
                    left: sidebarCollapsed ? (isMac ? '80px' : '0px') : `${sidebarWidth - 80}px`,
                    paddingLeft: '8px',
                    paddingRight: '8px',
                }}
            >
                <div className="pointer-events-auto" style={{ WebkitAppRegion: 'no-drag' } as React.CSSProperties}>
                    <Button
                        variant="ghost"
                        size="sm"
                        onClick={toggleSidebar}
                        className="h-7 w-7 p-0 opacity-60 hover:opacity-100 transition-opacity duration-200"
                        title={sidebarCollapsed ? t('sidebar.expand') : t('sidebar.collapse')}
                    >
                        <PanelLeftDashed size={14} className={`transition-transform duration-300 ${sidebarCollapsed ? 'rotate-180' : ''}`} />
                    </Button>
                </div>
                <div className="pointer-events-auto" style={{ WebkitAppRegion: 'no-drag' } as React.CSSProperties}>
                    <Tooltip>
                        <TooltipTrigger asChild>
                            <Button
                                variant="ghost"
                                size="sm"
                                onClick={handleWriteClick}
                                className="h-7 w-7 p-0 opacity-60 hover:opacity-100 transition-opacity duration-200"
                            >
                                <SquarePen size={14} />
                            </Button>
                        </TooltipTrigger>
                        <TooltipContent side="left">
                            <div className="flex items-center gap-2">
                                <span>{t('chat.compose')}</span>
                                <span className="text-muted-foreground bg-muted px-1.5 py-0.5 rounded text-[10px] font-mono">
                                    {settings?.keybindings?.newChatThread}
                                </span>
                            </div>
                        </TooltipContent>
                    </Tooltip>
                </div>
            </div>
        </div>
    );
}
