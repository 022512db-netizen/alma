import { useState } from 'react';
import { Button } from '@/components/ui/button';
import { cn } from '@/lib/utils';
import { Bomb, CalendarClock, Camera, Cog, ImageIcon, MessageSquare, Music, Paperclip, Users } from 'lucide-react';
import { useI18n } from '@/hooks';
import { SidebarModeSwitcher } from '@/components/SidebarModeSwitcher';
import { PromptAppsMenuItems } from '@/components/prompt-apps/PromptAppsMenu';
import { useIsWin98Theme } from '@/hooks/useIsWin98Theme';
import { usePlatformContext } from '@/contexts/usePlatformContext';

/**
 * The sidebar "more" menu items, shared between the separate popover window
 * (macOS/Windows, src/pages/MoreMenuWindow.tsx) and the in-app popover host
 * (Linux, src/components/InAppMoreMenu.tsx). All actions route through the
 * same `window.moreMenu.emit` IPC so the sidebars' existing `onAction`
 * listeners work identically for both hosts.
 */
export function MoreMenuContent({
    showExternalThreads,
    onToggleExternalThreads,
    onClose,
}: {
    showExternalThreads: boolean;
    onToggleExternalThreads: (next: boolean) => void;
    onClose: () => void;
}) {
    const { t } = useI18n();
    const [isSettingsClicked, setIsSettingsClicked] = useState(false);
    // This popover is its own window on macOS/Windows, but ThemeProvider runs
    // there too and mirrors the theme onto <html>, so the hook reads correctly
    // in both hosts.
    const isRetroWindows = useIsWin98Theme();
    const { platform } = usePlatformContext();
    const hasLocalWindows = platform !== 'connected';

    return (
        <>
            <SidebarModeSwitcher />
            <div className="h-px bg-border my-1" />
            {hasLocalWindows && (
                <>
                    <PromptAppsMenuItems
                        appsListMaxHeight={240}
                        onOpenManager={() => {
                            window.moreMenu.emit('open-prompt-apps-manager');
                            onClose();
                        }}
                        onRunApp={app => {
                            if (window.promptAppRunner?.open) {
                                window.promptAppRunner.open(app);
                            }
                            onClose();
                        }}
                    />
                    <div className="h-px bg-border my-1" />
                    <Button
                        variant="ghost"
                        size="sm"
                        className="justify-start gap-2 px-2"
                        onClick={() => {
                            onClose();
                            window.galleryWindow?.open().catch(console.error);
                        }}
                    >
                        <ImageIcon size={14} />
                        <span className="text-sm">{t('gallery.title')}</span>
                    </Button>
                    <Button
                        variant="ghost"
                        size="sm"
                        className="justify-start gap-2 px-2"
                        onClick={() => {
                            onClose();
                            window.liveCodingWindow?.open().catch(console.error);
                        }}
                    >
                        <Music size={14} />
                        <span className="text-sm">{t('liveCoding.title')}</span>
                    </Button>
                    <Button
                        variant="ghost"
                        size="sm"
                        className="justify-start gap-2 px-2"
                        onClick={() => {
                            // Close first: on macOS/Windows this menu is its own window,
                            // and the capture host lives in the main window.
                            onClose();
                            window.moreMenu.emit('open-window-capture');
                        }}
                    >
                        <Camera size={14} />
                        <span className="text-sm">{t('capture.title')}</span>
                    </Button>
                    <Button
                        variant="ghost"
                        size="sm"
                        className="justify-start gap-2 px-2"
                        onClick={() => {
                            onClose();
                            window.moreMenu.emit('open-team');
                        }}
                    >
                        <Users size={14} />
                        <span className="text-sm">Team</span>
                    </Button>
                    {/* These two used to be permanent rows at the top of every
                        sidebar; they live here now (and in the command palette). */}
                    <Button
                        variant="ghost"
                        size="sm"
                        className="justify-start gap-2 px-2"
                        onClick={() => {
                            onClose();
                            window.moreMenu.emit('open-time-clues');
                        }}
                    >
                        <CalendarClock size={14} />
                        <span className="text-sm">{t('timeClues.title')}</span>
                    </Button>
                    <Button
                        variant="ghost"
                        size="sm"
                        className="justify-start gap-2 px-2"
                        onClick={() => {
                            onClose();
                            window.moreMenu.emit('open-references');
                        }}
                    >
                        <Paperclip size={14} />
                        <span className="text-sm">{t('references.scratch.title')}</span>
                    </Button>
                </>
            )}
            <Button
                variant="ghost"
                size="sm"
                className="justify-start gap-2 px-2"
                onClick={() => {
                    setIsSettingsClicked(true);
                    setTimeout(() => setIsSettingsClicked(false), 300);
                    onClose();
                    window.settingsWindow?.open().catch(console.error);
                }}
            >
                <Cog size={14} className={cn('transition-transform duration-300 ease-out', isSettingsClicked && 'rotate-90')} />
                <span className="text-sm">{t('settings.title')}</span>
            </Button>
            {isRetroWindows && hasLocalWindows && (
                <>
                    <div className="h-px bg-border my-1" />
                    <Button
                        variant="ghost"
                        size="sm"
                        className="justify-start gap-2 px-2"
                        onClick={() => {
                            onClose();
                            window.minesweeperWindow?.open().catch(console.error);
                        }}
                    >
                        <Bomb size={14} />
                        <span className="text-sm">{t('minesweeper.title')}</span>
                    </Button>
                </>
            )}
            <div className="h-px bg-border my-1" />
            <Button
                variant="ghost"
                size="sm"
                className="justify-start gap-2 px-2"
                onClick={() => {
                    const next = !showExternalThreads;
                    onToggleExternalThreads(next);
                    window.moreMenu.emit('toggle-external-threads', next);
                    onClose();
                }}
            >
                <MessageSquare size={14} />
                <span className="text-sm">{showExternalThreads ? t('sidebar.hideExternalChats') : t('sidebar.showExternalChats')}</span>
            </Button>
        </>
    );
}
