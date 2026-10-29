import * as React from 'react';
import { useCallback, useEffect, useMemo, useState } from 'react';
import { useLocation, useNavigate } from 'react-router-dom';
import { toast } from 'sonner';
import {
    Bell,
    BellOff,
    Check,
    ChevronDown,
    ChevronRight,
    Loader2,
    MoreHorizontal,
    Pencil,
    Plus,
    RefreshCw,
    Settings2,
    SquarePen,
    SquareTerminal,
    X,
} from 'lucide-react';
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
    shortCwd,
    snapshotPanes,
    snapshotTabs,
    tabDisplayName,
    type AgentKind,
    type HerdrTab,
    type HerdrWorkspace,
} from '@/lib/herdr/models';
import { SidebarSideToggle } from './SidebarSideToggle';
import { HostRouteLine, useHostName, useRouteLook } from './HostRouteLine';
import { AddComputerDialog, CloseConfirm, ManageComputersDialog, NewWorkspaceDialog, RenameDialog } from './HerdrDialogs';
import { useShortTime } from './time';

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

const EARLIER_KEY = 'alma.herdr.earlierOpen';
const projectKey = (host: string) => `alma.herdr.project.${host}`;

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
    const [projectMenu, setProjectMenu] = useState(false);
    const [adding, setAdding] = useState(false);
    const [managing, setManaging] = useState(false);
    const [newWorkspace, setNewWorkspace] = useState(false);
    const [pending, setPending] = useState<Pending>(null);
    const [starting, setStarting] = useState(false);
    const [earlierOpen, setEarlierOpen] = useState(() => readStored(EARLIER_KEY) === '1');
    const toggleEarlier = () =>
        setEarlierOpen(open => {
            writeStored(EARLIER_KEY, open ? null : '1');
            return !open;
        });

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

    const openPane = (paneID: string | null) => {
        if (host && paneID) navigate(paneRoute(host.id, paneID));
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
        if (host.remote) void window.almaHerdrRemote?.connect(host.id).catch(() => {});
        store.kick();
    };

    // New tabs go to the project in view, else next to the one being looked at.
    const currentWorkspace = project ?? (activePane && workspaces.find(w => w.id === activePane.workspaceID)) ?? workspaces[0] ?? null;
    const projectMuted = !!project && !!agents?.muted?.has(project.id);

    return (
        <div
            className={cn(
                'm-2.5 bg-background dark:bg-sidebar shadow-[0_8px_32px_-12px_rgba(15,23,42,0.35)] dark:shadow-[0_8px_32px_-12px_rgba(0,0,0,0.6)] flex flex-col relative overflow-hidden',
                isMac ? 'rounded-[calc(26px_-_0.625rem)]' : 'rounded-md',
                'h-[calc(100vh-1.25rem)]',
                'border border-border/40 dark:border-white/[0.08]',
                isMac &&
                    'before:absolute before:inset-0 before:rounded-[calc(26px_-_0.625rem)] before:bg-gradient-to-r before:from-white/20 before:via-transparent before:to-transparent before:pointer-events-none dark:before:hidden',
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
                        />
                    </PopoverContent>
                </Popover>
                <span className="flex-1" />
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
                                                <SquareTerminal className="size-4 text-muted-foreground" />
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

            {workspaces.length > 1 && (
                <div className="relative z-10 mx-[8px] mb-[5px] flex shrink-0">
                    <Popover open={projectMenu} onOpenChange={setProjectMenu}>
                        <PopoverTrigger asChild>
                            <button
                                type="button"
                                className="flex h-[22px] min-w-0 items-center gap-[3px] rounded-[6px] px-[8px] text-left text-[12px] text-foreground/45 transition-colors hover:text-foreground data-[state=open]:text-foreground"
                            >
                                <span className="truncate text-left">{project ? project.label : t('herdr.sidebar.allProjects')}</span>
                                <ChevronDown className="size-[11px] shrink-0" />
                            </button>
                        </PopoverTrigger>
                        <PopoverContent align="start" className="w-56 p-1">
                            <div role="menu" className="max-h-80 overflow-y-auto">
                                {[null, ...workspaces].map(w => (
                                    <button
                                        key={w?.id ?? ''}
                                        type="button"
                                        role="menuitemradio"
                                        aria-checked={(project?.id ?? null) === (w?.id ?? null)}
                                        className={menuItem}
                                        onClick={() => (setProjectMenu(false), setProject(w?.id ?? null))}
                                    >
                                        <span className="min-w-0 flex-1 truncate text-left">{w ? w.label : t('herdr.sidebar.allProjects')}</span>
                                        {(project?.id ?? null) === (w?.id ?? null) && <Check className="size-3.5 shrink-0 text-foreground" />}
                                    </button>
                                ))}
                            </div>
                        </PopoverContent>
                    </Popover>
                </div>
            )}

            <nav
                aria-label={t('herdr.sidebar.agentsOn', { name: hostName(host) })}
                className={cn('relative z-10 flex min-h-0 flex-1 flex-col overflow-y-auto px-[8px] pb-[10px]', agents && !agents.live && 'opacity-60')}
            >
                <ConversationList
                    agents={agents}
                    host={host}
                    store={store}
                    project={project}
                    activePaneID={activePaneID}
                    earlierOpen={earlierOpen}
                    onToggleEarlier={toggleEarlier}
                    onOpen={openPane}
                    onNewWorkspace={() => setNewWorkspace(true)}
                    onPending={setPending}
                    fail={fail}
                />
            </nav>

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
            {store && <NewWorkspaceDialog open={newWorkspace} onOpenChange={setNewWorkspace} store={store} onCreated={openPane} />}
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
}: {
    hosts: HerdrHost[];
    selected: string;
    canRemember: boolean;
    onSelect: (id: string) => void;
    onAdd: () => void;
    onManage: () => void;
}) {
    const { t } = useI18n();
    const hostName = useHostName();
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

type Section = 'today' | 'yesterday' | 'earlier';

function ConversationList({
    agents,
    host,
    store,
    project,
    activePaneID,
    earlierOpen,
    onToggleEarlier,
    onOpen,
    onNewWorkspace,
    onPending,
    fail,
}: {
    agents: AgentsState | null;
    host: HerdrHost | null;
    store: AgentsStore | null;
    project: HerdrWorkspace | null;
    activePaneID: string | null;
    earlierOpen: boolean;
    onToggleEarlier: () => void;
    onOpen: (paneID: string) => void;
    onNewWorkspace: () => void;
    onPending: (p: Pending) => void;
    fail: (title: string) => (e: unknown) => void;
}) {
    const { t } = useI18n();
    const hostName = useHostName();
    const activity = useActivity(store);
    const now = useNow(60_000);
    const list = useMemo(() => (agents ? conversations(agents.snapshot, activity, project?.id ?? null) : []), [agents, activity, project]);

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
    if (list.length === 0) return <Placeholder title={t('herdr.sidebar.nothingHere')} />;

    const today = new Date(now);
    today.setHours(0, 0, 0, 0);
    const startOfToday = today.getTime();
    const startOfYesterday = startOfToday - 86_400_000;
    // What is asking or working is happening now, whatever its last message says.
    const sectionOf = (c: Conversation): Section =>
        (c.pane.agent && (c.pane.agentStatus === 'blocked' || c.pane.agentStatus === 'working')) || (c.time !== null && c.time >= startOfToday)
            ? 'today'
            : c.time !== null && c.time >= startOfYesterday
              ? 'yesterday'
              : 'earlier';
    const sections: Record<Section, Conversation[]> = { today: [], yesterday: [], earlier: [] };
    for (const c of list) sections[sectionOf(c)].push(c);
    const activeTab = activePaneID ? findPane(s, activePaneID)?.tabID : null;
    // The open conversation stays in sight even when it is an old one.
    const showEarlier = earlierOpen || sections.earlier.some(c => c.tab.id === activeTab);

    const rows = (items: Conversation[]) =>
        items.map(c => (
            <ConversationRow
                key={c.tab.id}
                c={c}
                now={now}
                active={c.tab.id === activeTab}
                project={project ? null : (findWorkspace(s, c.tab.workspaceID)?.label ?? null)}
                muted={!!agents.mutedTabs?.has(c.tab.id) || !!agents.muted?.has(c.tab.workspaceID)}
                tabMuted={agents.mutedTabs ? agents.mutedTabs.has(c.tab.id) : null}
                onOpen={() => onOpen(c.pane.id)}
                onPending={onPending}
                onMute={on => void store?.setMuted({ tab: c.tab }, on).catch(fail(t('herdr.menu.muteFailed')))}
            />
        ));

    const heading = (label: string) => (
        <div className="px-[8px] pt-[14px] pb-[5px] text-left text-[11.5px] leading-[17px] text-foreground/45 first:pt-[4px]">{label}</div>
    );

    return (
        <>
            {sections.today.length > 0 && heading(t('herdr.sidebar.today'))}
            {rows(sections.today)}
            {sections.yesterday.length > 0 && heading(t('herdr.sidebar.yesterday'))}
            {rows(sections.yesterday)}
            {sections.earlier.length > 0 && (
                <button
                    type="button"
                    aria-expanded={showEarlier}
                    onClick={onToggleEarlier}
                    className="flex items-center gap-[4px] px-[8px] pt-[14px] pb-[5px] text-left text-[11.5px] leading-[17px] text-foreground/45 transition-colors first:pt-[4px] hover:text-foreground"
                >
                    {t('herdr.sidebar.earlier')}
                    <span aria-hidden>·</span>
                    <span className="tabular-nums">{sections.earlier.length}</span>
                    <ChevronRight className={cn('size-[11px] transition-transform', showEarlier && 'rotate-90')} />
                </button>
            )}
            {showEarlier && rows(sections.earlier)}
        </>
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
    return (
        <ContextMenu>
            <ContextMenuTrigger asChild>
                <button
                    type="button"
                    aria-current={active || undefined}
                    onClick={onOpen}
                    title={[project, shortCwd(c.pane.cwd)].filter(Boolean).join(' · ') || undefined}
                    className={cn(
                        'flex h-[32px] shrink-0 items-center gap-[8px] rounded-[7px] px-[8px] text-left text-[13.5px] leading-[20px] transition-colors',
                        active ? 'bg-foreground/[0.07] text-foreground' : 'text-foreground/[0.78] hover:bg-foreground/[0.035]'
                    )}
                >
                    <span className={cn('min-w-0 flex-1 truncate text-left', c.unread && 'font-semibold text-foreground')}>{c.title}</span>
                    {muted && <BellOff className="size-[12px] shrink-0 text-foreground/30" />}
                    {status === 'blocked' ? (
                        <span
                            className={cn(
                                'shrink-0 rounded-full px-[7px] text-[11px] leading-[18px] font-medium text-foreground',
                                active ? 'bg-background shadow-[0_0_0_0.5px_var(--border)]' : 'bg-foreground/[0.07]'
                            )}
                        >
                            {t('herdr.sidebar.needsYou')}
                        </span>
                    ) : status === 'working' ? (
                        <span className="shrink-0 text-[11.5px] text-foreground/45">{t('herdr.sidebar.working')}</span>
                    ) : c.time !== null ? (
                        <span className="shrink-0 text-[11.5px] tabular-nums text-foreground/[0.28]">{shortTime(c.time, now)}</span>
                    ) : null}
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
