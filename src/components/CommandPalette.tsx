import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { matchPath, useLocation, useNavigate } from 'react-router-dom';
import { useTranslation } from 'react-i18next';
import { Command, CommandInput, CommandList, CommandGroup, CommandItem, CommandEmpty, CommandSeparator } from '@/components/ui/command';
import { cn } from '@/lib/utils';
import {
    useCommandPaletteItems,
    type ResolvedAction,
    type ResolvedSettingsToggle,
    type ResolvedSettingsDeep,
    type ResolvedSettingsNav,
} from '@/hooks/useCommandPaletteItems';
import { useResetLayout } from '@/hooks/useResetLayout';
import { usePlatformContext } from '@/contexts/usePlatformContext';
import { isMacKeyboard } from '@/lib/settings';
import { getChatSplitTreeStore, insertPane } from '@/lib/chatSplitTrees';
import { Button } from '@/components/ui/button';
import { Loader2, MessageSquare, ToggleLeft, ToggleRight, ChevronRight, Settings, Columns2, History, X, FileText } from 'lucide-react';
import { useArtifactWorkspaceContext } from '@/contexts/useArtifactWorkspaceContext';
import { forgetQuery, loadRecentQueries, matchProjectFiles, rememberQuery } from '@/lib/commandPaletteSearch';

interface CommandPaletteProps {
    open: boolean;
    onOpenChange: (open: boolean) => void;
}

export function CommandPalette({ open, onOpenChange }: CommandPaletteProps) {
    const navigate = useNavigate();
    const location = useLocation();
    const { platform } = usePlatformContext();
    // ⌘ on a Mac keyboard, also in a remote computer's window ('connected').
    const isMac = isMacKeyboard(platform);
    // The chat the window is showing; a thread result can open beside it.
    const routeThreadId = matchPath('/chat/:threadId', location.pathname)?.params.threadId ?? null;
    const canOpenBeside = routeThreadId !== null;
    const resetLayout = useResetLayout();
    const { t } = useTranslation();
    const [query, setQuery] = useState('');
    const [visible, setVisible] = useState(false);
    const containerRef = useRef<HTMLDivElement>(null);
    const [recentQueries, setRecentQueries] = useState<string[]>([]);
    const ws = useArtifactWorkspaceContext();

    const { actionItems, settingsNavItems, toggleItems, deepSettingsItems, threadResults, isSearchingThreads, handleToggle } = useCommandPaletteItems(
        query,
        open
    );

    // Mount/unmount animation + auto-focus input
    useEffect(() => {
        if (open) {
            setVisible(true);
            setRecentQueries(loadRecentQueries());
            const id = setTimeout(() => {
                const input = containerRef.current?.querySelector<HTMLInputElement>('[data-slot="command-input"]');
                input?.focus();
            }, 50);
            return () => clearTimeout(id);
        }
        setVisible(false);
        setQuery('');
    }, [open]);

    // Keyboard shortcuts: Escape, Ctrl+N/P (navigate), Ctrl+M (select)
    useEffect(() => {
        if (!open) return;
        const handler = (e: KeyboardEvent) => {
            if (e.key === 'Escape') {
                e.preventDefault();
                e.stopPropagation();
                onOpenChange(false);
                return;
            }
            // Ctrl+N → ArrowDown, Ctrl+P → ArrowUp, Ctrl+M → Enter
            if (e.ctrlKey && (e.key === 'n' || e.key === 'N')) {
                e.preventDefault();
                containerRef.current
                    ?.querySelector<HTMLInputElement>('[data-slot="command-input"]')
                    ?.dispatchEvent(new KeyboardEvent('keydown', { key: 'ArrowDown', bubbles: true }));
            } else if (e.ctrlKey && (e.key === 'p' || e.key === 'P')) {
                e.preventDefault();
                containerRef.current
                    ?.querySelector<HTMLInputElement>('[data-slot="command-input"]')
                    ?.dispatchEvent(new KeyboardEvent('keydown', { key: 'ArrowUp', bubbles: true }));
            } else if (e.ctrlKey && (e.key === 'm' || e.key === 'M')) {
                e.preventDefault();
                containerRef.current
                    ?.querySelector<HTMLInputElement>('[data-slot="command-input"]')
                    ?.dispatchEvent(new KeyboardEvent('keydown', { key: 'Enter', bubbles: true }));
            }
        };
        document.addEventListener('keydown', handler);
        return () => document.removeEventListener('keydown', handler);
    }, [open, onOpenChange]);

    // A query that led somewhere is worth offering again next time.
    const rememberCurrentQuery = useCallback(() => {
        rememberQuery(query);
    }, [query]);

    // The open chat's project files, searched in the tree the dock already loaded.
    const projectName = ws.workspacePath
        ? (ws.workspacePath
              .replace(/[\\/]+$/, '')
              .split(/[\\/]/)
              .pop() ?? '')
        : '';
    const canSearchFiles = routeThreadId !== null && ws.workspaceId !== null && ws.fileTree.length > 0;
    const fileMatches = useMemo(
        () => (canSearchFiles && query.trim().length >= 2 ? matchProjectFiles(ws.fileTree, query.trim()) : []),
        [canSearchFiles, ws.fileTree, query]
    );

    const handleFileSelect = useCallback(
        (path: string) => {
            rememberCurrentQuery();
            onOpenChange(false);
            ws.setActiveTab('files');
            ws.selectFile(path);
            ws.setIsOpen(true);
        },
        [ws, onOpenChange, rememberCurrentQuery]
    );

    const handleSettingsNav = useCallback(
        (tabId: string) => {
            rememberCurrentQuery();
            onOpenChange(false);
            if (window.settingsWindow) {
                window.settingsWindow.open(tabId).catch(console.error);
            }
        },
        [onOpenChange, rememberCurrentQuery]
    );

    const handleDeepSettingsNav = useCallback(
        (item: ResolvedSettingsDeep) => {
            rememberCurrentQuery();
            onOpenChange(false);
            if (window.settingsWindow) {
                const target = item.anchor ? `${item.tab}#${item.anchor}` : item.tab;
                window.settingsWindow.open(target).catch(console.error);
            }
        },
        [onOpenChange, rememberCurrentQuery]
    );

    const handleThreadSelect = useCallback(
        (threadId: string) => {
            rememberCurrentQuery();
            onOpenChange(false);
            navigate(`/chat/${threadId}`);
        },
        [onOpenChange, navigate, rememberCurrentQuery]
    );

    // Open a result as a split pane to the right of the current chat instead
    // of leaving it — the same tree a drag onto the chat's edge builds.
    const handleThreadOpenBeside = useCallback(
        (threadId: string) => {
            if (!routeThreadId || threadId === routeThreadId) {
                handleThreadSelect(threadId);
                return;
            }
            rememberCurrentQuery();
            onOpenChange(false);
            const store = getChatSplitTreeStore();
            store.set(insertPane(store.get(), routeThreadId, threadId, 'right'));
        },
        [routeThreadId, handleThreadSelect, onOpenChange, rememberCurrentQuery]
    );

    // ⌘↵ / Ctrl+↵ on a highlighted thread opens it beside. Capture phase so
    // cmdk's own Enter handling (plain navigate) never sees the key.
    useEffect(() => {
        if (!open || !routeThreadId) return;
        const handler = (e: KeyboardEvent) => {
            if (e.key !== 'Enter' || !(isMac ? e.metaKey : e.ctrlKey)) return;
            const row = containerRef.current?.querySelector<HTMLElement>('[cmdk-item][data-selected="true"][data-thread-id]');
            const threadId = row?.dataset.threadId;
            if (!threadId) return;
            e.preventDefault();
            e.stopPropagation();
            handleThreadOpenBeside(threadId);
        };
        document.addEventListener('keydown', handler, true);
        return () => document.removeEventListener('keydown', handler, true);
    }, [open, routeThreadId, isMac, handleThreadOpenBeside]);

    const onToggleSelect = useCallback(
        (item: ResolvedSettingsToggle) => {
            handleToggle(item);
        },
        [handleToggle]
    );

    const handleActionSelect = useCallback(
        (item: ResolvedAction) => {
            rememberCurrentQuery();
            onOpenChange(false);
            void Promise.resolve(item.run({ navigate, resetLayout })).catch(console.error);
        },
        [onOpenChange, navigate, resetLayout, rememberCurrentQuery]
    );

    if (!open) return null;

    const hasQuery = query.trim().length > 0;
    const showThreads = query.trim().length >= 2;

    return (
        <div
            className={cn(
                'fixed inset-0 z-[200] flex items-start justify-center pt-[15vh]',
                'transition-opacity duration-200',
                visible ? 'opacity-100' : 'opacity-0'
            )}
        >
            {/* Backdrop */}
            <div className="absolute inset-0 bg-black/40 backdrop-blur-[2px]" onClick={() => onOpenChange(false)} />

            {/* Palette */}
            <div
                ref={containerRef}
                className={cn(
                    'relative z-10 w-[640px] max-w-[90vw] rounded-2xl overflow-hidden',
                    'border border-white/20 shadow-2xl',
                    'bg-white/70 dark:bg-neutral-900/70 backdrop-blur-xl',
                    'transition-transform duration-200',
                    visible ? 'scale-100 translate-y-0' : 'scale-95 -translate-y-2'
                )}
                role="dialog"
                aria-modal="true"
            >
                <Command
                    shouldFilter={true}
                    filter={(value, search, keywords) => {
                        // Always show thread results (server-side filtered)
                        if (value.startsWith('thread:') || value.startsWith('file:')) return 1;
                        // Client-side filter for settings items
                        const haystack = [value, ...(keywords ?? [])].join(' ').toLowerCase();
                        const needle = search.toLowerCase();
                        // Support multi-word search
                        const terms = needle.split(/\s+/).filter(Boolean);
                        return terms.every(term => haystack.includes(term)) ? 1 : 0;
                    }}
                >
                    <CommandInput
                        placeholder={t('commandPalette.placeholder', 'Search threads, files, settings, actions...')}
                        value={query}
                        onValueChange={setQuery}
                        className="h-12 text-base"
                    />

                    <CommandList className="max-h-[360px] overflow-y-auto">
                        <CommandEmpty className="py-8 px-4 text-center text-sm text-muted-foreground">
                            {isSearchingThreads ? (
                                <span className="inline-flex items-center gap-2">
                                    <Loader2 className="animate-spin size-4" />
                                    {t('commandPalette.searching', 'Searching...')}
                                </span>
                            ) : (
                                t('commandPalette.noResults', 'No results found.')
                            )}
                        </CommandEmpty>

                        {/* Recent searches — picking one runs it again */}
                        {!hasQuery && recentQueries.length > 0 && (
                            <CommandGroup heading={t('commandPalette.group.recent', 'Recent Searches')}>
                                {recentQueries.map(q => (
                                    <CommandItem key={q} value={`recent:${q}`} className="group" onSelect={() => setQuery(q)}>
                                        <History className="size-4 text-muted-foreground" />
                                        <span className="flex-1 text-left truncate">{q}</span>
                                        <Button
                                            variant="ghost"
                                            size="icon-xs"
                                            title={t('commandPalette.removeRecent', 'Remove from history')}
                                            aria-label={t('commandPalette.removeRecent', 'Remove from history')}
                                            className="shrink-0 text-muted-foreground opacity-0 transition-opacity group-hover:opacity-100 group-data-[selected=true]:opacity-100"
                                            onPointerDown={e => e.stopPropagation()}
                                            onClick={e => {
                                                e.stopPropagation();
                                                setRecentQueries(forgetQuery(q));
                                            }}
                                        >
                                            <X className="size-3.5" />
                                        </Button>
                                    </CommandItem>
                                ))}
                            </CommandGroup>
                        )}

                        {/* Actions — every directly-invocable feature. Always
                            listed; cmdk's filter narrows them while typing. */}
                        {actionItems.length > 0 && (
                            <CommandGroup heading={t('commandPalette.group.actions', 'Actions')}>
                                {actionItems.map(item => (
                                    <CommandItem key={item.id} value={item.id} keywords={item.keywords} onSelect={() => handleActionSelect(item)}>
                                        <item.icon className="size-4 text-muted-foreground" />
                                        <span className="flex-1 text-left truncate">{item.label}</span>
                                        <ChevronRight className="size-3.5 text-muted-foreground/50" />
                                    </CommandItem>
                                ))}
                            </CommandGroup>
                        )}

                        {/* Quick Actions — only when no query */}
                        {!hasQuery && toggleItems.length > 0 && (
                            <CommandGroup heading={t('commandPalette.group.quickActions', 'Quick Actions')}>
                                {toggleItems.map(item => (
                                    <ToggleCommandItem key={item.id} item={item} onToggle={onToggleSelect} />
                                ))}
                            </CommandGroup>
                        )}

                        {/* Unified Settings — toggles + deep items + tab nav, only when searching */}
                        {hasQuery && (
                            <CommandGroup heading={t('commandPalette.group.settings', 'Settings')}>
                                {/* Inline toggles (quick actions that match) */}
                                {toggleItems.map(item => (
                                    <ToggleCommandItem key={item.id} item={item} onToggle={onToggleSelect} />
                                ))}
                                {/* Individual setting items (navigate to specific section) */}
                                {deepSettingsItems.map(item => (
                                    <CommandItem key={item.id} value={item.id} keywords={item.keywords} onSelect={() => handleDeepSettingsNav(item)}>
                                        <Settings className="size-4 text-muted-foreground" />
                                        <span className="flex-1 text-left truncate">{item.label}</span>
                                        <span className="shrink-0 text-[10px] text-muted-foreground/60">{item.tabLabel}</span>
                                    </CommandItem>
                                ))}
                                {/* Tab-level navigation (open entire settings page) */}
                                {settingsNavItems.map(item => (
                                    <SettingsNavCommandItem key={item.id} item={item} onSelect={handleSettingsNav} />
                                ))}
                            </CommandGroup>
                        )}

                        {/* Files in the open chat's project */}
                        {fileMatches.length > 0 && (
                            <>
                                <CommandSeparator />
                                <CommandGroup
                                    heading={
                                        projectName
                                            ? t('commandPalette.group.projectFilesIn', { name: projectName, defaultValue: 'Files in {{name}}' })
                                            : t('commandPalette.group.projectFiles', 'Project Files')
                                    }
                                >
                                    {fileMatches.map(file => (
                                        <CommandItem key={file.path} value={`file:${file.path}`} onSelect={() => handleFileSelect(file.path)}>
                                            <FileText className="size-4 shrink-0 text-muted-foreground" />
                                            <span className="shrink-0 max-w-[60%] truncate text-left">{file.name}</span>
                                            <span className="flex-1 min-w-0 truncate text-left text-xs text-muted-foreground/70">{file.dir}</span>
                                        </CommandItem>
                                    ))}
                                </CommandGroup>
                            </>
                        )}

                        {/* Thread results */}
                        {showThreads && (threadResults.length > 0 || isSearchingThreads) && (
                            <>
                                <CommandSeparator />
                                <CommandGroup heading={t('commandPalette.group.threads', 'Threads')}>
                                    {isSearchingThreads && threadResults.length === 0 && (
                                        <div className="flex items-center gap-2 px-2 py-3 text-sm text-muted-foreground">
                                            <Loader2 className="animate-spin size-4" />
                                            {t('commandPalette.searching', 'Searching...')}
                                        </div>
                                    )}
                                    {threadResults.map(item => (
                                        <CommandItem
                                            key={item.id}
                                            value={item.id}
                                            data-thread-id={item.threadId}
                                            className="group"
                                            onSelect={() => handleThreadSelect(item.threadId)}
                                        >
                                            <MessageSquare className="size-4 shrink-0 text-muted-foreground" />
                                            <div className="flex-1 min-w-0 text-left">
                                                <div className="text-sm truncate">{item.title}</div>
                                                {item.snippet && <div className="text-xs text-muted-foreground truncate">{item.snippet}</div>}
                                            </div>
                                            <span className="shrink-0 text-[10px] text-muted-foreground/60">{item.matchCount} matches</span>
                                            {canOpenBeside && item.threadId !== routeThreadId && (
                                                <Button
                                                    variant="ghost"
                                                    size="icon-xs"
                                                    title={t('commandPalette.openBeside', 'Open beside')}
                                                    aria-label={t('commandPalette.openBeside', 'Open beside')}
                                                    className="shrink-0 text-muted-foreground opacity-0 transition-opacity group-hover:opacity-100 group-data-[selected=true]:opacity-100"
                                                    onPointerDown={e => e.stopPropagation()}
                                                    onClick={e => {
                                                        e.stopPropagation();
                                                        handleThreadOpenBeside(item.threadId);
                                                    }}
                                                >
                                                    <Columns2 className="size-3.5" />
                                                </Button>
                                            )}
                                        </CommandItem>
                                    ))}
                                </CommandGroup>
                            </>
                        )}
                    </CommandList>

                    {/* Footer hints */}
                    <div className="flex items-center gap-3 border-t border-black/5 dark:border-white/10 px-3 py-2 text-[11px] text-muted-foreground/70">
                        <span>
                            <kbd className="px-1 py-0.5 rounded border border-border/50 text-[10px] font-mono">↑↓</kbd>{' '}
                            {t('commandPalette.hint.navigate', 'navigate')}
                        </span>
                        <span>
                            <kbd className="px-1 py-0.5 rounded border border-border/50 text-[10px] font-mono">↵</kbd>{' '}
                            {t('commandPalette.hint.select', 'select')}
                        </span>
                        {canOpenBeside && threadResults.length > 0 && (
                            <span>
                                <kbd className="px-1 py-0.5 rounded border border-border/50 text-[10px] font-mono">{isMac ? '⌘↵' : 'Ctrl+↵'}</kbd>{' '}
                                {t('commandPalette.hint.openBeside', 'open beside')}
                            </span>
                        )}
                        <span>
                            <kbd className="px-1 py-0.5 rounded border border-border/50 text-[10px] font-mono">esc</kbd>{' '}
                            {t('commandPalette.hint.close', 'close')}
                        </span>
                    </div>
                </Command>
            </div>
        </div>
    );
}

// ---------------------------------------------------------------------------
// Toggle item sub-component
// ---------------------------------------------------------------------------

function ToggleCommandItem({ item, onToggle }: { item: ResolvedSettingsToggle; onToggle: (item: ResolvedSettingsToggle) => void }) {
    const isOn = item.mode === 'cycle' ? undefined : Boolean(item.currentValue);
    const statusLabel = item.mode === 'cycle' ? item.currentCycleLabel : undefined;

    return (
        <CommandItem value={item.id} keywords={item.keywords} onSelect={() => onToggle(item)}>
            <item.icon className="size-4 text-muted-foreground" />
            <span className="flex-1 text-left truncate">{item.label}</span>
            {item.mode === 'cycle' ? (
                <span className="shrink-0 text-xs text-muted-foreground/70 px-1.5 py-0.5 rounded bg-muted/50">{statusLabel}</span>
            ) : isOn ? (
                <ToggleRight className="size-4 text-primary" />
            ) : (
                <ToggleLeft className="size-4 text-muted-foreground/50" />
            )}
        </CommandItem>
    );
}

function SettingsNavCommandItem({ item, onSelect }: { item: ResolvedSettingsNav; onSelect: (tabId: string) => void }) {
    return (
        <CommandItem value={`settings:${item.id}`} keywords={item.keywords} onSelect={() => onSelect(item.id)}>
            <item.icon className="size-4 text-muted-foreground" />
            <span className="flex-1 text-left truncate">{item.label}</span>
            <ChevronRight className="size-3.5 text-muted-foreground/50" />
        </CommandItem>
    );
}
