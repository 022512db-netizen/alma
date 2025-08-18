import * as React from 'react';
import { useNavigate, useLocation } from 'react-router-dom';
import { Button } from '@/components/ui/button';
import { cn } from '@/lib/utils';
import { newChatThreadManager as chatThreadManager, ChatThread } from '@/lib/newChatThreads';
import { CircleX, Cog } from 'lucide-react';
import { BroadcastMessage, ChatMessage } from '@/lib/chatApi';
import { useI18n } from '@/lib/useI18n';
import { useSettings } from '@/components/SettingsProvider';

interface SidebarProps {
    className?: string;
    collapsed?: boolean;
    onToggle?: () => void;
    width?: number;
    onWidthChange?: (width: number) => void;
    onResizingChange?: (isResizing: boolean) => void;
    minWidth?: number;
    maxWidth?: number;
}

export function Sidebar({ className, collapsed = false, width, onWidthChange, onResizingChange, minWidth = 200, maxWidth = 400 }: SidebarProps) {
    const { t } = useI18n();
    const navigate = useNavigate();
    const location = useLocation();
    const { settings } = useSettings();
    const [isResizing, setIsResizing] = React.useState(false);
    const [startX, setStartX] = React.useState(0);
    const [startWidth, setStartWidth] = React.useState(0);
    const [threads, setThreads] = React.useState<ChatThread[]>([]);
    const [highlightedThread, setHighlightedThread] = React.useState<string | null>(null);
    const sidebarRef = React.useRef<HTMLDivElement>(null);

    // Use settings width if not provided
    const actualWidth = width ?? settings?.ui?.sidebarWidth ?? 200;

    // Listen to chat history changes
    React.useEffect(() => {
        const unsubscribe = chatThreadManager.addListener((message: BroadcastMessage) => {
            if (
                message.type === 'thread_created' ||
                message.type === 'thread_updated' ||
                message.type === 'thread_deleted' ||
                message.type === 'thread_generating'
            ) {
                chatThreadManager.getThreads().then(setThreads);
            }

            // Handle thread focus with highlight animation
            if (message.type === 'thread_focus' && (message.data as ChatMessage).threadId) {
                const threadId = (message.data as ChatMessage).threadId;
                setHighlightedThread(threadId);

                // Clear highlight after animation
                setTimeout(() => {
                    setHighlightedThread(null);
                }, 1500);
            }
        });
        chatThreadManager.getThreads().then(setThreads);
        return unsubscribe;
    }, []);

    const handleMouseDown = React.useCallback(
        (e: React.MouseEvent) => {
            e.preventDefault();
            setIsResizing(true);
            onResizingChange?.(true);
            setStartX(e.clientX);
            setStartWidth(actualWidth);
        },
        [actualWidth, onResizingChange]
    );

    React.useEffect(() => {
        const handleMouseMove = (e: MouseEvent) => {
            if (!isResizing || collapsed) return;

            const deltaX = e.clientX - startX;
            const newWidth = startWidth + deltaX;
            const constrainedWidth = Math.max(minWidth, Math.min(maxWidth, newWidth));

            if (onWidthChange) {
                onWidthChange(constrainedWidth);
            }
        };

        const handleMouseUp = () => {
            setIsResizing(false);
            onResizingChange?.(false);
        };

        if (isResizing) {
            document.addEventListener('mousemove', handleMouseMove);
            document.addEventListener('mouseup', handleMouseUp);
            document.body.style.cursor = 'col-resize';
            document.body.style.userSelect = 'none';
        }

        return () => {
            document.removeEventListener('mousemove', handleMouseMove);
            document.removeEventListener('mouseup', handleMouseUp);
            document.body.style.cursor = '';
            document.body.style.userSelect = '';
        };
    }, [isResizing, collapsed, minWidth, maxWidth, onWidthChange, startX, startWidth, onResizingChange]);

    const sidebarStyle = { width: actualWidth };

    return (
        <div
            ref={sidebarRef}
            className={cn(
                'm-2 bg-background/95 backdrop-blur-sm rounded-[14px] shadow-lg flex flex-col relative overflow-hidden h-[calc(100vh-1rem)]',
                'border border-white/30',
                'before:absolute before:inset-0 before:rounded-[14px] before:bg-gradient-to-r before:from-white/20 before:via-transparent before:to-transparent before:pointer-events-none',
                'after:absolute after:top-0 after:left-0 after:w-[1px] after:h-full after:bg-gradient-to-b after:from-white/40 after:via-white/10 after:to-transparent after:pointer-events-none',
                'transition-opacity duration-500 ease-in-out',
                !isResizing && !collapsed && 'transition-all duration-300',
                collapsed && 'opacity-0 pointer-events-none',
                className
            )}
            style={sidebarStyle}
        >
            <div className="h-12 flex items-center bg-transparent relative z-10" style={{ WebkitAppRegion: 'drag' } as React.CSSProperties}></div>

            <div className="flex-1 p-2 relative z-10 overflow-hidden">
                {/* Chat history list */}
                <div className="space-y-1 overflow-y-auto max-h-full">
                    {threads.map(thread => {
                        const isActive = location.pathname === `/chat/${thread.id}`;
                        const isHighlighted = highlightedThread === thread.id;
                        return (
                            <div key={thread.id} className={cn('group relative chat-thread-title', isHighlighted && 'highlight')}>
                                <Button
                                    variant={isActive ? 'secondary' : 'ghost'}
                                    className={cn(
                                        'w-full justify-start h-auto py-2 px-3 pr-8 overflow-hidden transition-all duration-200',
                                        collapsed && 'justify-center px-2 pr-2'
                                    )}
                                    onClick={() => navigate(`/chat/${thread.id}`)}
                                >
                                    {!collapsed && (
                                        <div className="flex-1 text-left w-full">
                                            <div className={cn('truncate text-sm font-medium transition-all duration-200')}>{thread.title}</div>
                                            <div className="truncate text-xs text-muted-foreground">{thread.isGenerating ? t('common.loading') : ''}</div>
                                        </div>
                                    )}
                                </Button>
                                {!collapsed && (
                                    <button
                                        className="absolute cursor-pointer right-2 top-1/2 -translate-y-1/2 text-xs opacity-0 group-hover:opacity-100 transition-opacity"
                                        onClick={e => {
                                            e.stopPropagation();
                                            if (confirm(t('chat.clearHistory'))) {
                                                chatThreadManager.deleteThread(thread.id);
                                                if (isActive) {
                                                    navigate('/');
                                                }
                                            }
                                        }}
                                        title={t('common.delete')}
                                    >
                                        <CircleX size={14} />
                                    </button>
                                )}
                            </div>
                        );
                    })}

                    {threads.length === 0 && !collapsed && (
                        <div className="text-center text-muted-foreground text-sm py-8">
                            <p>{t('chat.clearHistory')}</p>
                            <p className="text-xs mt-1">{t('chat.newChat')}</p>
                        </div>
                    )}
                </div>
            </div>

            {!collapsed && (
                <div className="p-2">
                    <Button
                        variant="ghost"
                        size="sm"
                        className="p-0 justify-start"
                        onClick={() => {
                            if (window.settingsWindow) {
                                window.settingsWindow.open().catch(console.error);
                            }
                        }}
                    >
                        <Cog size={14} />
                    </Button>
                </div>
            )}

            {!collapsed && (
                <div
                    className={cn(
                        'absolute top-0 right-0 w-1 h-full cursor-col-resize bg-transparent hover:bg-border/50 transition-colors z-20',
                        isResizing && 'bg-border'
                    )}
                    onMouseDown={handleMouseDown}
                />
            )}
        </div>
    );
}
