import * as React from 'react';
import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { useLocation, useNavigate } from 'react-router-dom';
import { toast } from 'sonner';
import { AnimatePresence, MotionConfig, Reorder, motion } from 'framer-motion';
import { Bell, BellOff, ChevronDown, Loader2, MoreHorizontal, Pencil, Plus, RefreshCw, Settings2, SquarePen, X } from 'lucide-react';
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover';
import { ContextMenu, ContextMenuContent, ContextMenuItem, ContextMenuSeparator, ContextMenuTrigger } from '@/components/ui/context-menu';
import { Button } from '@/components/ui/button';
import { useI18n } from '@/hooks/useI18n';
import { useSettings } from '@/hooks';
import { usePlatformContext } from '@/contexts/usePlatformContext';
import { cn } from '@/lib/utils';
import { herdrHosts, type HerdrHost } from '@/lib/herdr/hosts';
import type { AgentsState, AgentsStore } from '@/lib/herdr/agentsStore';
import { attentionCount, conversations, useActivity, type Conversation } from '@/lib/herdr/activity';
import { agentsRoute, paneRoute, useAgents, useHerdrHosts, useNow, useSelectedHost } from '@/lib/herdr/hooks';
import {
    AGENT_KINDS,
    findPane,
    findWorkspace,
    latestTask,
    shortCwd,
    snapshotPanes,
    snapshotTabs,
    tabMoveOffset,
    tabDisplayName,
    type AgentKind,
    type HerdrTab,
    type HerdrWorkspace,
} from '@/lib/herdr/models';
import { SidebarSideToggle } from './SidebarSideToggle';
import { AgentMark } from './AgentMark';
import { HostRouteLine, useHostName, useRouteLook } from './HostRouteLine';
import { AddComputerDialog, CloseConfirm, ManageComputersDialog, NewWorkspaceDialog, RenameDialog } from './HerdrDialogs';
import { useShortTime } from './time';
import { requestPaneFocus } from './paneFocus';
import { ENTER, ITEM, LEAVE, Reveal, SPRING } from './motion';

interface HerdrSidebarProps {
    className?: string;
    collapsed?: boolean;
    onToggle?: () => void;
    width?: number;
    onWidthChange?: (width: number) => void;
    onResizingChange?: (isResizing: boolean) => void;
    onResetWidth?: () => void;
    minWidth?: number;
    maxWidth?: number;
}

const projectKey = (host: string) => `alma.herdr.project.${host}`;
const NEEDS_YOU_FOLDED = 'alma.herdr.needsYouFolded';

function readStored(key: string): string | null {
    try {
        return localStorage.getItem(key);
    } catch {
        return null;
    }
}

function writeStored(key: string, value: string | null): void {
    try {
        if (value === null) localStorage.removeItem(key);
        else localStorage.setItem(key, value);
    } catch {
        /* this window only */
    }
}

const menuItem =
    'flex h-8 w-full items-center gap-2 rounded-sm px-2 text-left text-sm outline-none hover:bg-muted focus-visible:bg-muted disabled:pointer-events-none disabled:opacity-50';
const sectionHeader = 'text-[11.5px] text-muted-foreground';

const errorText = (e: unknown) => (e instanceof Error ? e.message : String(e));

type Pending =
    | { kind: 'renameTab'; tab: HerdrTab }
    | { kind: 'renameWorkspace'; ws: HerdrWorkspace }
    | { kind: 'closeTab'; tab: HerdrTab }
    | { kind: 'closeWorkspace'; ws: HerdrWorkspace }
    | null;

/** The sidebar's herdr side: one computer's conversations, newest first, as a chat app lists them. */
export function HerdrSidebar({
    className,
    collapsed = false,
    width,
    onWidthChange,
    onResizingChange,
    onResetWidth,
    minWidth = 200,
    maxWidth = 400,
}: HerdrSidebarProps) {
    const { t } = useI18n();
    const { settings } = useSettings();
    const { isMac } = usePlatformContext();
    const navigate = useNavigate();
    const { pathname } = useLocation();
    const hosts = useHerdrHosts();
    const { host, store } = useSelectedHost();
    const agents = useAgents(store);
    const hostName = useHostName();
    const lookOf = useRouteLook();
    const routeLook = host ? lookOf(host) : null;
    const route = agentsRoute(pathname);
    const activePaneID = route && route.host === host?.id ? route.pane : null;

    const [hostMenu, setHostMenu] = useState(false);
    const [moreMenu, setMoreMenu] = useState(false);
    const [newTabMenu, setNewTabMenu] = useState(false);
    const [adding, setAdding] = useState(false);
    const [managing, setManaging] = useState(false);
    const [newWorkspace, setNewWorkspace] = useState(false);
    const [pending, setPending] = useState<Pending>(null);
    const [starting, setStarting] = useState(false);
    const [unreadOnly, setUnreadOnly] = useState(false);
    const [spaceMenu, setSpaceMenu] = useState(false);
    // Once the space chips scroll away, the header names the space and switches it.
    const [navEl, setNavEl] = useState<HTMLElement | null>(null);
    const [barEl, setBarEl] = useState<HTMLDivElement | null>(null);
    const [barGone, setBarGone] = useState(false);
    useEffect(() => {
        if (!navEl || !barEl) {
            setBarGone(false);
            return;
        }
        const io = new IntersectionObserver(([e]) => setBarGone(!e.isIntersecting), { root: navEl });
        io.observe(barEl);
        return () => io.disconnect();
    }, [navEl, barEl]);

    // One project at a time, or all of them, remembered per computer.
    const [projects, setProjects] = useState<Record<string, string | null>>({});
    const storedProject = host ? (host.id in projects ? projects[host.id] : readStored(projectKey(host.id))) : null;
    const setProject = (id: string | null) => {
        if (!host) return;
        setProjects(p => ({ ...p, [host.id]: id }));
        writeStored(projectKey(host.id), id);
    };

    // MARK: Resizing, as the Alma side does it

    const actualWidth = width ?? settings?.ui?.sidebarWidth ?? 200;
    const [isResizing, setIsResizing] = useState(false);
    const [startX, setStartX] = useState(0);
    const [startWidth, setStartWidth] = useState(0);

    const handleMouseDown = useCallback(
        (e: React.MouseEvent) => {
            e.preventDefault();
            setIsResizing(true);
            onResizingChange?.(true);
            setStartX(e.clientX);
            setStartWidth(actualWidth);
        },
        [actualWidth, onResizingChange]
    );

    useEffect(() => {
        if (!isResizing) return;
        const move = (e: MouseEvent) => {
            if (collapsed) return;
            onWidthChange?.(Math.max(minWidth, Math.min(maxWidth, startWidth + e.clientX - startX)));
        };
        const up = () => {
            setIsResizing(false);
            onResizingChange?.(false);
        };
        document.addEventListener('mousemove', move);
        document.addEventListener('mouseup', up);
        document.body.style.cursor = 'col-resize';
        document.body.style.userSelect = 'none';
        return () => {
            document.removeEventListener('mousemove', move);
            document.removeEventListener('mouseup', up);
            document.body.style.cursor = '';
            document.body.style.userSelect = '';
        };
    }, [isResizing, collapsed, minWidth, maxWidth, onWidthChange, startX, startWidth, onResizingChange]);

    // MARK: Actions

    const snapshot = agents?.snapshot;
    const activePane = snapshot && activePaneID ? findPane(snapshot, activePaneID) : null;
    const workspaces = snapshot?.workspaces ?? [];
    // A project that was closed since shows everything again.
    const project = (snapshot && storedProject && findWorkspace(snapshot, storedProject)) || null;
    const activity = useActivity(store);
    const unreadCount = useMemo(
        () => (snapshot ? conversations(snapshot, activity, project?.id ?? null).filter(c => c.unread).length : 0),
        [snapshot, activity, project]
    );

    // Picked here, so the pane opens ready to type into.
    const openPane = (paneID: string | null) => {
        if (!host || !paneID) return;
        requestPaneFocus(paneID);
        navigate(paneRoute(host.id, paneID));
    };

    const fail = (title: string) => (e: unknown) => toast.error(title, { description: errorText(e) });

    const newTab = async (ws: HerdrWorkspace, agent: AgentKind) => {
        if (!store || !snapshot || starting) return;
        setNewTabMenu(false);
        setStarting(true);
        try {
            const first = snapshotTabs(snapshot, ws.id)[0];
            const cwd = (first && snapshotPanes(snapshot, first.id)[0]?.cwd) ?? null;
            openPane(await store.newAgentTab(ws, cwd, agent));
        } catch (e) {
            fail(t('herdr.newTab.failed'))(e);
        } finally {
            setStarting(false);
        }
    };

    const reconnect = () => {
        setMoreMenu(false);
        if (!host || !store) return;
        // A remote link starts over from nothing: a dial already under way would just be waited on again.
        if (host.remote) herdrHosts.reconnect(host.id);
        else store.kick();
    };

    // New tabs go to the project in view, else next to the one being looked at.
    const currentWorkspace = project ?? (activePane && workspaces.find(w => w.id === activePane.workspaceID)) ?? workspaces[0] ?? null;
    const projectMuted = !!project && !!agents?.muted?.has(project.id);

    return (
        <div
            className={cn(
                'm-2.5 bg-background dark:bg-sidebar shadow-[0_8px_32px_-12px_rgba(15,23,42,0.35)] dark:shadow-[0_8px_32px_-12px_rgba(0,0,0,0.6)] flex flex-col relative overflow-hidden',
                isMac ? 'rounded-[var(--window-card-radius)]' : 'rounded-md',
                'h-[calc(100vh-1.25rem)]',
                'border border-border/40 dark:border-white/[0.08]',
                isMac &&
                    'before:absolute before:inset-0 before:rounded-[var(--window-card-radius)] before:bg-gradient-to-r before:from-white/20 before:via-transparent before:to-transparent before:pointer-events-none dark:before:hidden',
                isMac &&
                    'after:absolute after:left-0 after:w-[1px] after:top-[1px] after:h-[calc(100%-2px)] after:bg-gradient-to-b after:from-white/40 after:via-white/10 after:to-transparent after:pointer-events-none',
                isMac &&
                    'dark:after:bg-[linear-gradient(180deg,rgba(255,255,255,0)_0%,rgba(255,255,255,0.24)_20%,rgba(255,255,255,0.06)_68%,rgba(255,255,255,0)_100%)]',
                !isResizing && 'transition-all duration-500 ease-in-out',
                collapsed && 'opacity-0 pointer-events-none',
                className
            )}
            style={{ width: actualWidth, transform: 'translateZ(0)', willChange: 'transform', backfaceVisibility: 'hidden' }}
        >
            <div
                className="sidebar-titlebar-strip h-12 flex items-center bg-transparent relative z-10"
                onDoubleClick={e => {
                    if ((e.target as HTMLElement).closest('button, input, textarea, select, a, [role="button"], [data-no-zoom]')) return;
                    window.windowControls?.maximize?.().catch(() => {});
                }}
                style={{ WebkitAppRegion: 'drag' } as React.CSSProperties}
            ></div>

            {!collapsed && <SidebarSideToggle />}

            {/* Which computer, then which project: two quiet lines, as a chat app names its account and folder.
                The margins below keep the same ~20px of ink-to-ink air between the host's text, the project's and the first section heading's. */}
            <div className="relative z-10 mx-[8px] mt-[14px] mb-[8px] flex h-[28px] shrink-0 items-center gap-[2px]">
                <Popover open={hostMenu} onOpenChange={setHostMenu}>
                    <PopoverTrigger asChild>
                        <button
                            type="button"
                            title={routeLook?.text}
                            className="flex h-[28px] min-w-0 items-center gap-[4px] rounded-[6px] px-[8px] text-left transition-colors hover:bg-foreground/[0.04] data-[state=open]:bg-foreground/[0.04]"
                        >
                            <span className="min-w-0 truncate text-left text-[13.5px] font-semibold">{hostName(host)}</span>
                            <ChevronDown className="size-[12px] shrink-0 text-foreground/45" />
                        </button>
                    </PopoverTrigger>
                    <PopoverContent align="start" className="w-64 p-1">
                        <HostMenu
                            hosts={hosts.hosts}
                            selected={hosts.selected}
                            canRemember={hosts.canRemember}
                            onSelect={id => {
                                setHostMenu(false);
                                herdrHosts.select(id);
                                navigate('/agents');
                            }}
                            onAdd={() => {
                                setHostMenu(false);
                                setAdding(true);
                            }}
                            onManage={() => {
                                setHostMenu(false);
                                setManaging(true);
                            }}
                            onReconnect={ids => {
                                setHostMenu(false);
                                for (const id of ids) herdrHosts.reconnect(id);
                            }}
                        />
                    </PopoverContent>
                </Popover>
                <AnimatePresence initial={false}>
                    {barGone && workspaces.length > 1 && (
                        <motion.div
                            key="space"
                            initial={{ opacity: 0, y: 4 }}
                            animate={{ opacity: 1, y: 0, transition: ENTER }}
                            exit={{ opacity: 0, y: 4, transition: LEAVE }}
                            className="flex min-w-0 items-center"
                        >
                            <span className="shrink-0 text-[13.5px] text-foreground/25">/</span>
                            <Popover open={spaceMenu} onOpenChange={setSpaceMenu}>
                                <PopoverTrigger asChild>
                                    <button
                                        type="button"
                                        className="flex h-[28px] min-w-0 items-center gap-[4px] rounded-[6px] px-[6px] text-left transition-colors hover:bg-foreground/[0.04] data-[state=open]:bg-foreground/[0.04]"
                                    >
                                        <span className="min-w-0 truncate text-left text-[13.5px] font-medium text-foreground/75">
                                            {project?.label ?? t('herdr.sidebar.all')}
                                        </span>
                                        <ChevronDown className="size-[12px] shrink-0 text-foreground/45" />
                                    </button>
                                </PopoverTrigger>
                                <PopoverContent align="start" className="w-56 p-1">
                                    <div role="menu" className="max-h-[60vh] overflow-y-auto">
                                        {[null, ...workspaces].map(ws => {
                                            const id = ws?.id ?? null;
                                            return (
                                                <button
                                                    key={id ?? ''}
                                                    type="button"
                                                    role="menuitemradio"
                                                    aria-checked={(project?.id ?? null) === id}
                                                    className={menuItem}
                                                    onClick={() => {
                                                        setSpaceMenu(false);
                                                        setProject(id);
                                                        navEl?.scrollTo({ top: 0 });
                                                    }}
                                                >
                                                    <span
                                                        className={cn(
                                                            'size-1.5 shrink-0 rounded-full',
                                                            (project?.id ?? null) === id ? 'bg-foreground' : 'bg-transparent'
                                                        )}
                                                    />
                                                    <span className="min-w-0 flex-1 truncate text-left">{ws?.label ?? t('herdr.sidebar.all')}</span>
                                                    {ws && snapshot?.panes.some(p => p.workspaceID === ws.id && p.agent && p.agentStatus === 'blocked') && (
                                                        <StatusDot status="blocked" />
                                                    )}
                                                    {ws && agents?.muted?.has(ws.id) && <BellOff className="size-[12px] shrink-0 text-foreground/40" />}
                                                </button>
                                            );
                                        })}
                                    </div>
                                </PopoverContent>
                            </Popover>
                        </motion.div>
                    )}
                </AnimatePresence>
                <span className="flex-1" />
                {/* Shows itself only while something is unread, or while it is on, so it can be turned off again. */}
                <AnimatePresence initial={false}>
                    {(unreadCount > 0 || unreadOnly) && (
                        <motion.button
                            key="unread"
                            type="button"
                            aria-pressed={unreadOnly}
                            aria-label={t('herdr.sidebar.unread')}
                            title={unreadOnly ? t('herdr.sidebar.showAll') : t('herdr.sidebar.showUnread')}
                            onClick={() => setUnreadOnly(on => !on)}
                            initial={{ opacity: 0, scale: 0.85 }}
                            animate={{ opacity: 1, scale: 1, transition: ENTER }}
                            exit={{ opacity: 0, scale: 0.85, transition: LEAVE }}
                            className={cn(
                                // A bell and a count, in the sidebar's greys: a word would crowd the header.
                                // The bell is sized to the digits' cap height and nudged onto their centre line.
                                'mr-[2px] flex h-[18px] min-w-[18px] shrink-0 items-center justify-center gap-[4px] rounded-full px-[6px] text-[11px] leading-none font-medium tabular-nums transition-[color,background-color] duration-200 ease-out active:scale-[0.94]',
                                unreadOnly ? 'bg-foreground/[0.1] text-foreground' : 'text-foreground/45 hover:bg-foreground/[0.06] hover:text-foreground/80'
                            )}
                        >
                            <Bell
                                aria-hidden
                                className={cn(
                                    'size-[10px] translate-y-[0.5px] transition-colors duration-200',
                                    unreadOnly ? 'text-foreground' : 'text-foreground/45'
                                )}
                                strokeWidth={2.2}
                            />
                            {unreadCount > 0 && unreadCount}
                        </motion.button>
                    )}
                </AnimatePresence>
                <Popover open={moreMenu} onOpenChange={setMoreMenu}>
                    <PopoverTrigger asChild>
                        <Button
                            variant="ghost"
                            size="icon-sm"
                            aria-label={t('herdr.sidebar.more')}
                            className="shrink-0 text-foreground/45 hover:text-foreground"
                        >
                            <MoreHorizontal className="size-[15px]" />
                        </Button>
                    </PopoverTrigger>
                    <PopoverContent align="end" className="w-56 p-1">
                        <button type="button" className={menuItem} disabled={!agents?.herdrOnline} onClick={() => (setMoreMenu(false), setNewWorkspace(true))}>
                            <Plus className="size-4 text-muted-foreground" />
                            {t('herdr.newWorkspace.menu')}
                        </button>
                        {project && (
                            <>
                                <div className="my-1 h-px bg-border" />
                                <div className={cn(sectionHeader, 'truncate px-2 pb-1 pt-1 text-left')}>{project.label}</div>
                                <button
                                    type="button"
                                    className={menuItem}
                                    onClick={() => (setMoreMenu(false), setPending({ kind: 'renameWorkspace', ws: project }))}
                                >
                                    <Pencil className="size-4 text-muted-foreground" />
                                    {t('herdr.menu.renameWorkspace')}
                                </button>
                                {agents?.muted && (
                                    <button
                                        type="button"
                                        className={menuItem}
                                        onClick={() => {
                                            setMoreMenu(false);
                                            void store?.setMuted({ workspace: project }, !projectMuted).catch(fail(t('herdr.menu.muteFailed')));
                                        }}
                                    >
                                        {projectMuted ? (
                                            <Bell className="size-4 text-muted-foreground" />
                                        ) : (
                                            <BellOff className="size-4 text-muted-foreground" />
                                        )}
                                        {projectMuted ? t('herdr.menu.unmuteWorkspace') : t('herdr.menu.muteWorkspace')}
                                    </button>
                                )}
                                <button
                                    type="button"
                                    className={cn(menuItem, 'text-destructive')}
                                    onClick={() => (setMoreMenu(false), setPending({ kind: 'closeWorkspace', ws: project }))}
                                >
                                    <X className="size-4" />
                                    {t('herdr.menu.closeWorkspace')}
                                </button>
                            </>
                        )}
                        <div className="my-1 h-px bg-border" />
                        <button type="button" className={menuItem} onClick={reconnect}>
                            <RefreshCw className="size-4 text-muted-foreground" />
                            {t('herdr.sidebar.reconnect')}
                        </button>
                    </PopoverContent>
                </Popover>
                <Popover open={newTabMenu} onOpenChange={setNewTabMenu}>
                    <PopoverTrigger asChild>
                        <Button
                            variant="ghost"
                            size="icon-sm"
                            disabled={!store || !agents?.herdrOnline || starting}
                            aria-label={t('herdr.sidebar.newTab')}
                            title={t('herdr.sidebar.newTab')}
                            className="shrink-0 text-foreground/45 hover:text-foreground"
                        >
                            {starting ? <Loader2 className="size-3.5 animate-spin" /> : <SquarePen className="size-[15px]" />}
                        </Button>
                    </PopoverTrigger>
                    <PopoverContent align="end" className="w-60 p-1">
                        {workspaces.length === 0 ? (
                            <button type="button" className={menuItem} onClick={() => (setNewTabMenu(false), setNewWorkspace(true))}>
                                <Plus className="size-4 text-muted-foreground" />
                                {t('herdr.newWorkspace.menu')}
                            </button>
                        ) : (
                            <>
                                {currentWorkspace && (
                                    <>
                                        <div className={cn(sectionHeader, 'truncate px-2 pb-1 pt-1.5 text-left')}>{currentWorkspace.label}</div>
                                        {AGENT_KINDS.map(a => (
                                            <button key={a.kind} type="button" className={menuItem} onClick={() => void newTab(currentWorkspace, a.kind)}>
                                                <AgentMark agent={a.kind} className="size-4" />
                                                {a.title}
                                            </button>
                                        ))}
                                    </>
                                )}
                                {workspaces.length > 1 && (
                                    <>
                                        <div className="my-1 h-px bg-border" />
                                        <div className={cn(sectionHeader, 'px-2 pb-1 pt-1 text-left')}>{t('herdr.newTab.elsewhere')}</div>
                                        <div className="max-h-48 overflow-y-auto">
                                            {workspaces
                                                .filter(w => w !== currentWorkspace)
                                                .map(w => (
                                                    <button key={w.id} type="button" className={menuItem} onClick={() => void newTab(w, 'claude')}>
                                                        <span className="flex-1 truncate text-left">{w.label}</span>
                                                        <span className="text-xs text-muted-foreground">Claude Code</span>
                                                    </button>
                                                ))}
                                        </div>
                                    </>
                                )}
                                <div className="my-1 h-px bg-border" />
                                <button type="button" className={menuItem} onClick={() => (setNewTabMenu(false), setNewWorkspace(true))}>
                                    <Plus className="size-4 text-muted-foreground" />
                                    {t('herdr.newWorkspace.menu')}
                                </button>
                            </>
                        )}
                    </PopoverContent>
                </Popover>
            </div>

            {/* layoutScroll: the active row's highlight slides true while the list is scrolled. */}
            <motion.nav
                ref={setNavEl}
                layoutScroll
                aria-label={t('herdr.sidebar.agentsOn', { name: hostName(host) })}
                className={cn('relative z-10 flex min-h-0 flex-1 flex-col overflow-y-auto px-[8px] pb-[10px]', agents && !agents.live && 'opacity-60')}
            >
                <MotionConfig reducedMotion="user">
                    <ConversationList
                        agents={agents}
                        host={host}
                        store={store}
                        project={project}
                        activePaneID={activePaneID}
                        onProject={setProject}
                        barRef={setBarEl}
                        onOpen={openPane}
                        onNewWorkspace={() => setNewWorkspace(true)}
                        unreadOnly={unreadOnly}
                        onShowAll={() => setUnreadOnly(false)}
                        onPending={setPending}
                        fail={fail}
                    />
                </MotionConfig>
            </motion.nav>

            {!collapsed && (
                <div
                    className={cn(
                        'absolute top-0 right-0 w-1 h-full cursor-col-resize bg-transparent hover:bg-border/50 transition-colors z-20',
                        isResizing && 'bg-border'
                    )}
                    title={onResetWidth ? t('layout.dividerHint') : undefined}
                    onMouseDown={handleMouseDown}
                    onDoubleClick={onResetWidth}
                />
            )}

            <AddComputerDialog
                open={adding}
                onOpenChange={setAdding}
                onAdded={id => {
                    herdrHosts.select(id);
                    navigate('/agents');
                }}
            />
            <ManageComputersDialog open={managing} onOpenChange={setManaging} hosts={hosts.hosts} />
            {store && <NewWorkspaceDialog open={newWorkspace} onOpenChange={setNewWorkspace} store={store} local={!host?.remote} onCreated={openPane} />}
            <RenameDialog
                open={pending?.kind === 'renameTab' || pending?.kind === 'renameWorkspace'}
                title={pending?.kind === 'renameWorkspace' ? t('herdr.rename.workspaceTitle') : t('herdr.rename.tabTitle')}
                initial={pending?.kind === 'renameTab' ? pending.tab.label : pending?.kind === 'renameWorkspace' ? pending.ws.label : ''}
                onOpenChange={o => !o && setPending(null)}
                onRename={async label => {
                    if (!store) return;
                    if (pending?.kind === 'renameTab') await store.rename(pending.tab, label);
                    else if (pending?.kind === 'renameWorkspace') await store.renameWorkspace(pending.ws, label);
                }}
            />
            <CloseConfirm
                open={pending?.kind === 'closeTab' || pending?.kind === 'closeWorkspace'}
                title={t('herdr.close.title', {
                    name: pending?.kind === 'closeTab' ? tabDisplayName(pending.tab) : pending?.kind === 'closeWorkspace' ? pending.ws.label : '',
                })}
                description={pending?.kind === 'closeWorkspace' ? t('herdr.close.workspaceDescription') : t('herdr.close.tabDescription')}
                action={pending?.kind === 'closeWorkspace' ? t('herdr.close.workspaceAction') : t('herdr.close.tabAction')}
                onOpenChange={o => !o && setPending(null)}
                onConfirm={() => {
                    const p = pending;
                    setPending(null);
                    if (!store || !p) return;
                    const leaving =
                        activePane &&
                        ((p.kind === 'closeTab' && activePane.tabID === p.tab.id) || (p.kind === 'closeWorkspace' && activePane.workspaceID === p.ws.id));
                    const done = p.kind === 'closeTab' ? store.close(p.tab) : p.kind === 'closeWorkspace' ? store.closeWorkspace(p.ws) : null;
                    void done?.then(() => leaving && navigate('/agents'), fail(t('herdr.close.failed')));
                }}
            />
        </div>
    );
}

function HostMenu({
    hosts,
    selected,
    canRemember,
    onSelect,
    onAdd,
    onManage,
    onReconnect,
}: {
    hosts: HerdrHost[];
    selected: string;
    canRemember: boolean;
    onSelect: (id: string) => void;
    onAdd: () => void;
    onManage: () => void;
    onReconnect: (ids: string[]) => void;
}) {
    const { t } = useI18n();
    const hostName = useHostName();
    const away = hosts.filter(h => h.remote && h.status && h.status.state !== 'ready' && h.status.state !== 'idle').map(h => h.id);
    return (
        <div role="menu">
            <div className={cn(sectionHeader, 'px-2 pb-1 pt-1.5 text-left')}>{t('herdr.host.computers')}</div>
            {hosts.map(h => (
                <button
                    key={h.id}
                    type="button"
                    role="menuitemradio"
                    aria-checked={h.id === selected}
                    className={cn(menuItem, 'h-auto min-h-8 py-1')}
                    onClick={() => onSelect(h.id)}
                >
                    <span className={cn('size-1.5 shrink-0 rounded-full', h.id === selected ? 'bg-foreground' : 'bg-transparent')} />
                    <span className="flex min-w-0 flex-1 flex-col text-left">
                        <span className="truncate text-left">{hostName(h)}</span>
                        <HostRouteLine host={h} />
                    </span>
                    <HostNeedsCount id={h.id} />
                </button>
            ))}
            <div className="my-1 h-px bg-border" />
            {away.length > 0 && (
                <button type="button" role="menuitem" className={menuItem} onClick={() => onReconnect(away)}>
                    <RefreshCw className="size-4 text-muted-foreground" />
                    {t('herdr.host.reconnect')}
                </button>
            )}
            <button
                type="button"
                role="menuitem"
                className={menuItem}
                disabled={!canRemember}
                title={canRemember ? undefined : t('herdr.host.noKeychain')}
                onClick={onAdd}
            >
                <Plus className="size-4 text-muted-foreground" />
                {t('herdr.host.add')}
            </button>
            {hosts.some(h => h.remote) && (
                <button type="button" role="menuitem" className={menuItem} onClick={onManage}>
                    <Settings2 className="size-4 text-muted-foreground" />
                    {t('herdr.host.manage')}
                </button>
            )}
        </div>
    );
}

/** Waiting agents on a computer this window already follows; others aren't dialed just to count. */
function HostNeedsCount({ id }: { id: string }) {
    const store = herdrHosts.running(id);
    const agents = useAgents(store);
    const activity = useActivity(store);
    const n = agents ? attentionCount(agents.snapshot, activity) : 0;
    if (!n) return null;
    return <span className="rounded-[5px] bg-muted px-1.5 text-[11px] font-medium tabular-nums text-foreground">{n}</span>;
}

function ConversationList({
    agents,
    host,
    store,
    project,
    activePaneID,
    onProject,
    barRef,
    onOpen,
    onNewWorkspace,
    unreadOnly,
    onShowAll,
    onPending,
    fail,
}: {
    agents: AgentsState | null;
    host: HerdrHost | null;
    store: AgentsStore | null;
    project: HerdrWorkspace | null;
    activePaneID: string | null;
    onProject: (id: string | null) => void;
    barRef: (el: HTMLDivElement | null) => void;
    onOpen: (paneID: string) => void;
    onNewWorkspace: () => void;
    /** Only the tabs with something unread, and the one open. */
    unreadOnly: boolean;
    onShowAll: () => void;
    onPending: (p: Pending) => void;
    fail: (title: string) => (e: unknown) => void;
}) {
    const { t } = useI18n();
    const hostName = useHostName();
    const activity = useActivity(store);
    const now = useNow(60_000);
    const list = useMemo(() => (agents ? conversations(agents.snapshot, activity, project?.id ?? null) : []), [agents, activity, project]);
    // Folded, "Needs You" keeps to its one header line; the same agents are in the list below.
    const [folded, setFolded] = useState(() => readStored(NEEDS_YOU_FOLDED) === '1');
    const fold = () =>
        setFolded(f => {
            writeStored(NEEDS_YOU_FOLDED, f ? null : '1');
            return !f;
        });

    if (!agents || agents.available === null) {
        const failing = host?.status && (host.status.state === 'error' || host.status.state === 'closed');
        return (
            <Placeholder
                title={failing ? t('herdr.empty.unreachable', { name: hostName(host) }) : t('herdr.empty.connecting')}
                detail={failing ? host?.status?.error : undefined}
                spinner={!failing}
            />
        );
    }
    if (!agents.available) return <Placeholder title={t('herdr.empty.tooOld')} />;
    if (!agents.herdrOnline)
        return (
            <Placeholder
                title={t('herdr.empty.offline')}
                detail={agents.offlineReason ? `${t('herdr.empty.offlineDetail')} ${agents.offlineReason}.` : t('herdr.empty.offlineDetail')}
            />
        );

    const s = agents.snapshot;
    // herdr says it is up a moment before the first snapshot arrives.
    if (s.workspaces.length === 0 && !agents.live) return <Placeholder title={t('herdr.empty.connecting')} spinner />;
    if (s.workspaces.length === 0) {
        return (
            <Placeholder title={t('herdr.empty.noWorkspaces')} detail={t('herdr.empty.noWorkspacesDetail')}>
                <Button size="sm" variant="outline" className="mt-3" onClick={onNewWorkspace}>
                    {t('herdr.newWorkspace.menu')}
                </Button>
            </Placeholder>
        );
    }

    const activeTab = activePaneID ? findPane(s, activePaneID)?.tabID : null;
    const mutedSpaces = agents.muted ?? null;
    // Questions first, then finished agents the user hasn't read yet, as the
    // Dock count reckons them: a Done one leaves once it has been opened
    // (Discord: Fu Hsi). A question stays until it is answered.
    const urgent = [
        ...list.filter(c => c.pane.agent && c.pane.agentStatus === 'blocked'),
        ...list.filter(c => c.pane.agent && c.pane.agentStatus === 'done' && c.unread),
    ];
    // The tab open stays while it is read, so reading it doesn't pull it out from under the pointer.
    const shown = unreadOnly ? list.filter(c => c.unread || c.tab.id === activeTab) : list;
    // Every space with its tabs in herdr's order; a lone one is already named by its chip.
    const groups = (project ? [project] : s.workspaces)
        .map(ws => ({ ws, items: shown.filter(c => c.tab.workspaceID === ws.id) }))
        .filter(g => g.items.length > 0 || (project && !unreadOnly));

    return (
        <>
            {s.workspaces.length > 1 && (
                <WorkspaceBar
                    barRef={barRef}
                    workspaces={s.workspaces}
                    selected={project?.id ?? null}
                    waiting={id => s.panes.some(p => p.workspaceID === id && p.agent && p.agentStatus === 'blocked')}
                    muted={mutedSpaces}
                    onSelect={onProject}
                    onPending={onPending}
                    onMute={(ws, on) => void store?.setMuted({ workspace: ws }, on).catch(fail(t('herdr.menu.muteFailed')))}
                />
            )}
            <AnimatePresence initial={false}>
                {urgent.length > 0 && (
                    <motion.div
                        key="needs-you"
                        initial={{ height: 0, opacity: 0 }}
                        animate={{ height: 'auto', opacity: 1, transition: { height: SPRING, opacity: ENTER } }}
                        exit={{ height: 0, opacity: 0, transition: { height: SPRING, opacity: LEAVE } }}
                        className="shrink-0 overflow-hidden"
                    >
                        <div className="mb-[2px] pt-[7px]">
                            <button
                                type="button"
                                aria-expanded={!folded}
                                onClick={fold}
                                className="flex w-full items-center gap-[6px] rounded-[6px] px-[8px] py-[3px] text-left text-[11.5px] font-semibold leading-[17px] text-foreground/45 transition-colors hover:text-foreground/70"
                            >
                                <span className="text-left">{t('herdr.sidebar.needsYou')}</span>
                                <AnimatePresence initial={false}>
                                    {folded && (
                                        <motion.span
                                            key="count"
                                            initial={{ opacity: 0, scale: 0.8 }}
                                            animate={{ opacity: 1, scale: 1, transition: ENTER }}
                                            exit={{ opacity: 0, scale: 0.8, transition: LEAVE }}
                                            className="flex items-center gap-[5px] font-normal tabular-nums"
                                        >
                                            {urgent.some(c => c.pane.agentStatus === 'blocked') && <StatusDot status="blocked" />}
                                            {urgent.length}
                                        </motion.span>
                                    )}
                                </AnimatePresence>
                                <span className="flex-1" />
                                <ChevronDown className={cn('size-[12px] shrink-0 transition-transform duration-200 ease-out', folded && '-rotate-90')} />
                            </button>
                            <Reveal open={!folded} className="relative flex flex-col gap-[4px] pt-[3px]">
                                <AnimatePresence initial={false} mode="popLayout">
                                    {urgent.map(c => (
                                        <motion.div key={c.tab.id} layout="position" {...ITEM}>
                                            <NeedsYouCard
                                                c={c}
                                                active={c.tab.id === activeTab}
                                                space={findWorkspace(s, c.tab.workspaceID)?.label ?? ''}
                                                onOpen={() => onOpen(c.pane.id)}
                                            />
                                        </motion.div>
                                    ))}
                                </AnimatePresence>
                            </Reveal>
                        </div>
                    </motion.div>
                )}
            </AnimatePresence>
            {unreadOnly && shown.length === 0 ? (
                <Placeholder title={t('herdr.sidebar.allRead')}>
                    <Button size="sm" variant="ghost" className="mt-2 text-foreground/60" onClick={onShowAll}>
                        {t('herdr.sidebar.showAll')}
                    </Button>
                </Placeholder>
            ) : list.length === 0 ? (
                <Placeholder title={t('herdr.sidebar.nothingHere')} />
            ) : (
                // Keyed throughout, so a space chosen, a tab opened or closed, makes
                // the rest close ranks rather than jump.
                <AnimatePresence initial={false} mode="popLayout">
                    {groups.map(({ ws, items }) => (
                        <motion.div key={`ws:${ws.id}`} layout="position" {...ITEM} className="group/space flex shrink-0 flex-col">
                            {project ? (
                                <div className="h-[8px] shrink-0" />
                            ) : (
                                <div className="shrink-0 px-[8px] pt-[14px] pb-[5px] text-left text-[11.5px] leading-[17px] text-foreground/45 group-first/space:pt-[4px]">
                                    <span className="block truncate text-left">{ws.label}</span>
                                </div>
                            )}
                            <SpaceRows
                                items={items}
                                tabIDs={snapshotTabs(s, ws.id).map(tab => tab.id)}
                                onMove={
                                    store
                                        ? (tab, offset) =>
                                              void store.moveTab(tab, offset).catch(e => toast.error(t('herdr.menu.moveFailed', { error: errorText(e) })))
                                        : null
                                }
                            >
                                {c => (
                                    <ConversationRow
                                        c={c}
                                        now={now}
                                        active={c.tab.id === activeTab}
                                        project={project ? null : ws.label}
                                        muted={!!agents.mutedTabs?.has(c.tab.id) || !!mutedSpaces?.has(c.tab.workspaceID)}
                                        tabMuted={agents.mutedTabs ? agents.mutedTabs.has(c.tab.id) : null}
                                        onOpen={() => onOpen(c.pane.id)}
                                        onPending={onPending}
                                        onMute={on => void store?.setMuted({ tab: c.tab }, on).catch(fail(t('herdr.menu.muteFailed')))}
                                    />
                                )}
                            </SpaceRows>
                        </motion.div>
                    ))}
                </AnimatePresence>
            )}
        </>
    );
}

/**
 * A space's rows, in herdr's order. Dragging one moves it among them: the
 * others make way as it goes, and the drop is one tab.move to herdr.
 */
function SpaceRows({
    items,
    tabIDs,
    onMove,
    children,
}: {
    items: Conversation[];
    /** Every tab of the space in herdr's order, the ones not listed too. */
    tabIDs: string[];
    onMove: ((tab: HerdrTab, offset: number) => void) | null;
    children: (c: Conversation) => React.ReactNode;
}) {
    // The order while a row is dragged; herdr's otherwise.
    const [order, setOrder] = useState<string[] | null>(null);
    const [dragging, setDragging] = useState<string | null>(null);
    const latest = useRef<string[] | null>(null);
    // A drag ends with a click on the row it let go of; that isn't an open.
    const dragged = useRef(false);

    const byID = new Map(items.map(c => [c.tab.id, c]));
    const shown = order ? [...order.flatMap(id => byID.get(id) ?? []), ...items.filter(c => !order.includes(c.tab.id))] : items;
    const ids = shown.map(c => c.tab.id);

    if (!onMove || items.length < 2) {
        return (
            <AnimatePresence initial={false} mode="popLayout">
                {items.map(c => (
                    <motion.div key={c.tab.id} layout="position" {...ITEM} className="flex shrink-0 flex-col">
                        {children(c)}
                    </motion.div>
                ))}
            </AnimatePresence>
        );
    }

    return (
        <Reorder.Group
            as="div"
            axis="y"
            values={ids}
            onReorder={next => {
                latest.current = next;
                setOrder(next);
            }}
            className="flex flex-col"
        >
            <AnimatePresence initial={false} mode="popLayout">
                {shown.map(c => (
                    <Reorder.Item
                        key={c.tab.id}
                        value={c.tab.id}
                        as="div"
                        layout="position"
                        {...ITEM}
                        whileDrag={{ scale: 1.02 }}
                        onDragStart={() => {
                            dragged.current = true;
                            latest.current = ids;
                            setOrder(ids);
                            setDragging(c.tab.id);
                        }}
                        onDragEnd={() => {
                            const offset = latest.current && tabMoveOffset(tabIDs, c.tab.id, latest.current);
                            if (offset != null) onMove(c.tab, offset);
                            latest.current = null;
                            setOrder(null);
                            setDragging(null);
                            setTimeout(() => (dragged.current = false));
                        }}
                        onClickCapture={e => {
                            if (!dragged.current) return;
                            e.preventDefault();
                            e.stopPropagation();
                        }}
                        className={cn(
                            'relative flex shrink-0 flex-col rounded-[7px]',
                            dragging === c.tab.id &&
                                'z-10 bg-background shadow-[0_4px_14px_-4px_rgba(0,0,0,0.25),0_0_0_0.5px_rgba(0,0,0,0.08)] dark:bg-sidebar dark:shadow-[0_6px_18px_-4px_rgba(0,0,0,0.6),0_0_0_0.5px_rgba(255,255,255,0.08)]'
                        )}
                    >
                        {children(c)}
                    </Reorder.Item>
                ))}
            </AnimatePresence>
        </Reorder.Group>
    );
}

const STATUS_DOT: Record<string, string> = { blocked: 'bg-orange-500', done: 'bg-emerald-500', working: 'bg-foreground/40' };

function StatusDot({ status }: { status: string }) {
    return (
        <span className="relative flex size-[7px] shrink-0">
            {/* A few pulses when the agent starts waiting, then a still dot: an agent can sit on
                "needs input" for hours, and an endless ping redraws the window at the display rate
                the whole time (src/index.css .herdr-blocked-ping). */}
            {status === 'blocked' && (
                <span className={cn('herdr-blocked-ping absolute inset-0 rounded-full opacity-40 motion-reduce:hidden', STATUS_DOT[status])} />
            )}
            <span className={cn('relative size-[7px] rounded-full', STATUS_DOT[status])} />
        </span>
    );
}

/** One click to show a single space, as the phone's chip bar does, but wrapped so every space is in sight
 *  without scrolling sideways. A dot marks one with an agent waiting on you. */
function WorkspaceBar({
    barRef,
    workspaces,
    selected,
    waiting,
    muted,
    onSelect,
    onPending,
    onMute,
}: {
    barRef: (el: HTMLDivElement | null) => void;
    workspaces: HerdrWorkspace[];
    selected: string | null;
    waiting: (id: string) => boolean;
    muted: ReadonlySet<string> | null;
    onSelect: (id: string | null) => void;
    onPending: (p: Pending) => void;
    onMute: (ws: HerdrWorkspace, on: boolean) => void;
}) {
    const { t } = useI18n();
    const chip = (id: string | null, label: string, ws?: HerdrWorkspace) => {
        const on = selected === id;
        return (
            <button
                key={id ?? ''}
                type="button"
                aria-pressed={on}
                onClick={() => onSelect(id)}
                className={cn(
                    // One weight either way: a chip that grew bolder when chosen would push its neighbours.
                    'relative flex h-[26px] min-w-0 max-w-full items-center gap-[5px] rounded-full px-[11px] text-[12.5px] font-medium transition-[color,background-color,transform] duration-150 ease-out active:scale-[0.96]',
                    on ? 'text-background' : 'bg-foreground/[0.06] text-foreground/75 hover:bg-foreground/[0.1]'
                )}
            >
                {on && <motion.span layoutId="herdr-space-chip" transition={SPRING} className="absolute inset-0 rounded-full bg-foreground" />}
                {ws && waiting(ws.id) && (
                    <span className="relative">
                        <StatusDot status="blocked" />
                    </span>
                )}
                <span className="relative truncate text-left">{label}</span>
                {ws && muted?.has(ws.id) && <BellOff className={cn('relative size-[11px] shrink-0', on ? 'text-background/70' : 'text-foreground/40')} />}
            </button>
        );
    };
    return (
        <div ref={barRef} className="flex shrink-0 flex-wrap gap-[6px] pt-[2px] pb-[2px]">
            {chip(null, t('herdr.sidebar.all'))}
            {workspaces.map(ws => (
                <ContextMenu key={ws.id}>
                    <ContextMenuTrigger asChild>{chip(ws.id, ws.label, ws)}</ContextMenuTrigger>
                    <ContextMenuContent className="w-52">
                        <ContextMenuItem onSelect={() => onPending({ kind: 'renameWorkspace', ws })}>
                            <Pencil className="mr-2 size-4" />
                            {t('herdr.menu.renameWorkspace')}
                        </ContextMenuItem>
                        {muted && (
                            <ContextMenuItem onSelect={() => onMute(ws, !muted.has(ws.id))}>
                                {muted.has(ws.id) ? <Bell className="mr-2 size-4" /> : <BellOff className="mr-2 size-4" />}
                                {muted.has(ws.id) ? t('herdr.menu.unmuteWorkspace') : t('herdr.menu.muteWorkspace')}
                            </ContextMenuItem>
                        )}
                        <ContextMenuSeparator />
                        <ContextMenuItem className="text-destructive focus:text-destructive" onSelect={() => onPending({ kind: 'closeWorkspace', ws })}>
                            <X className="mr-2 size-4" />
                            {t('herdr.menu.closeWorkspace')}
                        </ContextMenuItem>
                    </ContextMenuContent>
                </ContextMenu>
            ))}
        </div>
    );
}

/** An agent asking a question or just finished: a card under the phone's "Needs You", stacked to fit a sidebar. */
function NeedsYouCard({ c, active, space, onOpen }: { c: Conversation; active: boolean; space: string; onOpen: () => void }) {
    const { t } = useI18n();
    const blocked = c.pane.agentStatus === 'blocked';
    // What the agent was doing, else where it is; the space stays in the tooltip.
    const task = latestTask(c.pane, c.title);
    return (
        <button
            type="button"
            onClick={onOpen}
            title={task ? space : undefined}
            aria-current={active || undefined}
            className={cn(
                'flex w-full flex-col rounded-[10px] border px-[10px] py-[7px] text-left transition-[color,background-color,border-color,transform] duration-150 ease-out active:scale-[0.98]',
                active ? 'border-foreground/20 bg-foreground/[0.07]' : 'border-foreground/[0.08] bg-foreground/[0.025] hover:bg-foreground/[0.05]'
            )}
        >
            <span className="flex w-full items-center gap-[7px]">
                <AgentMark agent={c.pane.sessionAgent ?? c.pane.agent} small muted={!active} />
                <span className="min-w-0 flex-1 truncate text-left text-[13px] font-semibold leading-[18px] text-foreground">{c.title}</span>
                <span className="flex shrink-0 items-center gap-[5px] text-[11px] leading-[15px] text-foreground/50">
                    <StatusDot status={c.pane.agentStatus} />
                    {blocked ? t('herdr.sidebar.needsInput') : t('herdr.sidebar.done')}
                </span>
            </span>
            <span className="mt-[1px] w-full truncate pl-[18px] text-left text-[11px] leading-[15px] text-foreground/45">{task ?? space}</span>
        </button>
    );
}

function ConversationRow({
    c,
    now,
    active,
    project,
    muted,
    tabMuted,
    onOpen,
    onPending,
    onMute,
}: {
    c: Conversation;
    now: number;
    active: boolean;
    /** The project's name, when the list shows them all. */
    project: string | null;
    muted: boolean;
    /** null when the host's Alma can't mute a tab. */
    tabMuted: boolean | null;
    onOpen: () => void;
    onPending: (p: Pending) => void;
    onMute: (on: boolean) => void;
}) {
    const { t } = useI18n();
    const shortTime = useShortTime();
    const status = c.pane.agent ? c.pane.agentStatus : null;
    // What sits at the row's end, so a change of state crossfades rather than snaps.
    const accessory = status === 'blocked' || status === 'working' || status === 'done' ? status : 'time';
    // The title is what the session began with; this line is what it is doing now.
    const task = latestTask(c.pane, c.title);
    return (
        <ContextMenu>
            <ContextMenuTrigger asChild>
                <button
                    type="button"
                    aria-current={active || undefined}
                    onClick={onOpen}
                    title={[project, shortCwd(c.pane.cwd)].filter(Boolean).join(' · ') || undefined}
                    className={cn(
                        'relative isolate flex shrink-0 items-center gap-[8px] rounded-[7px] px-[8px] text-left text-[13.5px] leading-[20px] transition-[color,background-color,transform] duration-150 ease-out active:scale-[0.985]',
                        // Two lines: the mark and the state stay on the title's line.
                        task ? 'min-h-[32px] items-start py-[5px]' : 'h-[32px]',
                        active ? 'text-foreground' : 'text-foreground/[0.78] hover:bg-foreground/[0.035]'
                    )}
                >
                    {/* One highlight that glides from the row left to the row chosen, as the space chips' pill does. */}
                    {active && (
                        <motion.span layoutId="herdr-active-row" transition={SPRING} className="absolute inset-0 -z-10 rounded-[7px] bg-foreground/[0.07]" />
                    )}
                    {/* Small and grey, in its colours only on the open tab: the title is what the row is about. */}
                    <AgentMark
                        agent={c.pane.sessionAgent ?? c.pane.agent}
                        small
                        muted={!active}
                        className={cn('transition-colors duration-200', task && 'mt-[4.5px]')}
                    />
                    <span className="flex min-w-0 flex-1 flex-col text-left">
                        <span className={cn('truncate text-left', c.unread && 'font-semibold text-foreground')}>{c.title}</span>
                        {task && <span className="truncate text-left text-[11.5px] leading-[15px] text-foreground/45">{task}</span>}
                    </span>
                    {muted && <BellOff className="size-[12px] shrink-0 text-foreground/30" />}
                    <AnimatePresence initial={false} mode="popLayout">
                        <motion.span
                            key={accessory}
                            initial={{ opacity: 0, scale: 0.8 }}
                            animate={{ opacity: 1, scale: 1, transition: ENTER }}
                            exit={{ opacity: 0, scale: 0.8, transition: LEAVE }}
                            className={cn('flex shrink-0 items-center', task && 'h-[20px]')}
                        >
                            {status === 'blocked' ? (
                                <span className="flex items-center gap-[5px] text-[11.5px] text-foreground/55">
                                    <StatusDot status="blocked" />
                                    {t('herdr.sidebar.needsInput')}
                                </span>
                            ) : status === 'working' ? (
                                <Loader2 className="size-[12px] animate-spin text-foreground/40" aria-label={t('herdr.sidebar.working')} />
                            ) : status === 'done' ? (
                                <StatusDot status="done" />
                            ) : c.time !== null ? (
                                <span className="text-[11.5px] tabular-nums text-foreground/[0.28]">{shortTime(c.time, now)}</span>
                            ) : null}
                        </motion.span>
                    </AnimatePresence>
                </button>
            </ContextMenuTrigger>
            <ContextMenuContent className="w-52">
                <ContextMenuItem onSelect={() => onPending({ kind: 'renameTab', tab: c.tab })}>
                    <Pencil className="mr-2 size-4" />
                    {t('herdr.menu.renameTab')}
                </ContextMenuItem>
                {tabMuted !== null && (
                    <ContextMenuItem onSelect={() => onMute(!tabMuted)}>
                        {tabMuted ? <Bell className="mr-2 size-4" /> : <BellOff className="mr-2 size-4" />}
                        {tabMuted ? t('herdr.menu.unmuteTab') : t('herdr.menu.muteTab')}
                    </ContextMenuItem>
                )}
                <ContextMenuSeparator />
                <ContextMenuItem className="text-destructive focus:text-destructive" onSelect={() => onPending({ kind: 'closeTab', tab: c.tab })}>
                    <X className="mr-2 size-4" />
                    {t('herdr.menu.closeTab')}
                </ContextMenuItem>
            </ContextMenuContent>
        </ContextMenu>
    );
}

function Placeholder({ title, detail, spinner, children }: { title: string; detail?: string; spinner?: boolean; children?: React.ReactNode }) {
    return (
        <div className="flex flex-1 flex-col items-center justify-center px-4 py-10 text-center">
            {spinner && <Loader2 className="mb-3 size-4 animate-spin text-muted-foreground" />}
            <p className="text-[13px] font-medium">{title}</p>
            {detail && <p className="mt-1 text-xs leading-relaxed text-muted-foreground">{detail}</p>}
            {children}
        </div>
    );
}
