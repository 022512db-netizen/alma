import { memo, useCallback, useContext, useEffect, useMemo, useState } from 'react';
import i18n from '@/lib/i18n';
import { useIsWin98Theme } from '@/hooks/useIsWin98Theme';
import { createPortal } from 'react-dom';
import { ListTree, PanelRight, AppWindow, FolderOpen, Copy, Globe } from 'lucide-react';
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover';
import { usePlatformContext } from '@/contexts/usePlatformContext';
import { cn } from '@/lib/utils';
import type { ChatMessage } from '@/types/chat';
import type { AssistantEndResource } from '../../../electron/database-schema';
import { aggregateThreadResources, type ThreadSourceItem } from '@/lib/aggregateThreadResources';
import { FILE_TYPE_ICONS, FileIcon, GlobeIcon, getFileResourceKind, fileBasename } from '@/components/ChatMessageEndResources';
import { getHostname } from '@/lib/webSearchUtils';
import { useArtifactWorkspaceContext } from '@/contexts/useArtifactWorkspaceContext';
import { ArtifactPanelContext } from '@/contexts/artifactPanelContextDef';
import { workspaceApiClient } from '@/services/workspaceApiClient';
import { workspaceRelativePath } from '@/lib/workspaceRelativePath';

interface ThreadResourcesButtonProps {
    messages: ChatMessage[] | undefined;
    workspacePath: string | null;
}

/** Max rows shown per section before a "Show N more" expander (mirrors Codex's compact panel). */
const SECTION_LIMIT = 6;

function openWithDefaultApp(path: string) {
    window.systemFile?.openInPreview?.(path).catch(() => {});
}

function openExternalUrl(url: string) {
    if (/^https?:\/\//i.test(url)) {
        window.systemFile?.openExternal?.(url).catch(() => {});
    } else {
        window.systemFile?.openInPreview?.(url).catch(() => {});
    }
}

function revealInFolder(path: string) {
    window.systemFile?.showItemInFolder?.(path).catch(() => {});
}

function copyText(text: string) {
    if (window.electronClipboard?.writeText) {
        window.electronClipboard.writeText(text).catch(() => {});
    } else if (navigator.clipboard?.writeText) {
        navigator.clipboard.writeText(text).catch(() => {});
    }
}

/** Absolute path → workspace-relative, or null if outside the workspace. */
/** Workspace-relative path → is it a directory in the loaded file tree? */
function isTreeDirectory(nodes: import('@/contexts/artifactWorkspaceContextDef').FileTreeNode[], relPath: string): boolean {
    if (relPath === '') return true;
    for (const node of nodes) {
        if (node.path === relPath) return node.type === 'directory';
        if (node.children && relPath.startsWith(`${node.path}/`)) return isTreeDirectory(node.children, relPath);
    }
    return false;
}

function toWorkspaceRelative(absPath: string, workspacePath: string | null): string | null {
    return workspaceRelativePath(absPath, workspacePath) || null;
}

/** Parent directory of a path, or null if it has no directory component. */
function parentDir(p: string): string | null {
    const idx = Math.max(p.lastIndexOf('/'), p.lastIndexOf('\\'));
    return idx > 0 ? p.slice(0, idx) : null;
}

function MenuAction({ icon, label, onClick }: { icon: React.ReactNode; label: string; onClick: () => void }) {
    return (
        <button
            type="button"
            onClick={onClick}
            className="mb-0.5 flex w-full items-center gap-2.5 rounded-md px-2 py-1.5 text-left text-sm transition-colors last:mb-0 hover:bg-muted focus:bg-muted focus:outline-none"
        >
            <span className="shrink-0 text-muted-foreground">{icon}</span>
            <span className="min-w-0 flex-1 truncate text-foreground">{label}</span>
        </button>
    );
}

function SectionLabel({ children }: { children: React.ReactNode }) {
    return <div className="px-2 pb-1 pt-2 text-[11px] font-medium uppercase tracking-wide text-muted-foreground/70">{children}</div>;
}

function ShowMoreButton({ expanded, hiddenCount, onToggle }: { expanded: boolean; hiddenCount: number; onToggle: () => void }) {
    return (
        <button
            type="button"
            onClick={onToggle}
            className="flex w-full items-center rounded-md px-2 py-1.5 text-left text-xs text-muted-foreground/80 transition-colors hover:bg-muted hover:text-foreground focus:bg-muted focus:outline-none"
        >
            <span className="pl-[38px]">{expanded ? 'Show less' : `Show ${hiddenCount} more`}</span>
        </button>
    );
}

interface RowContext {
    workspacePath: string | null;
    workspaceId: string | null;
    openInSidebar: (path: string) => void;
    onDone: () => void;
}

/** An Output row that pops up an action menu (how to open it) on click. */
function OutputRow({ resource, ctx }: { resource: AssistantEndResource; ctx: RowContext }) {
    const [menuOpen, setMenuOpen] = useState(false);
    const { isMac } = usePlatformContext();
    const isFile = resource.type === 'file' && !!resource.path;
    const path = resource.path ?? '';
    const target = resource.target ?? '';

    const Icon = isFile ? (FILE_TYPE_ICONS[getFileResourceKind(path)] ?? FileIcon) : GlobeIcon;
    const label = resource.title ?? (isFile ? fileBasename(path) : /^https?:\/\//i.test(target) ? getHostname(target) : target);
    const title = isFile ? path : target;
    // Prefer the model/skill-supplied description; otherwise fall back to the parent
    // directory (files) or hostname (URLs) so every item has a meaningful second line.
    const subtitle = resource.description ?? (isFile ? parentDir(path) : /^https?:\/\//i.test(target) ? getHostname(target) : null);

    // The sidebar can host any file (workspace-relative for in-workspace files, absolute
    // for external ones), so the only requirement is an active artifact workspace.
    const sidebarEligible = isFile && !!ctx.workspaceId;
    const run = (fn: () => void) => () => {
        fn();
        setMenuOpen(false);
        ctx.onDone();
    };

    return (
        <Popover open={menuOpen} onOpenChange={setMenuOpen}>
            <PopoverTrigger asChild>
                <button
                    type="button"
                    title={title}
                    className="flex w-full min-w-0 items-center gap-2.5 rounded-md px-2 py-1.5 text-left transition-colors hover:bg-muted focus:bg-muted focus:outline-none data-[state=open]:bg-muted"
                >
                    <span className="flex size-7 shrink-0 items-center justify-center rounded-md bg-muted text-muted-foreground">
                        <Icon className="size-4" />
                    </span>
                    <span className="flex min-w-0 flex-1 flex-col text-left">
                        <span className="truncate text-sm text-foreground">{label}</span>
                        {subtitle && <span className="truncate text-xs text-muted-foreground">{subtitle}</span>}
                    </span>
                </button>
            </PopoverTrigger>
            <PopoverContent
                side="left"
                align="start"
                sideOffset={6}
                className="z-[130] w-56 rounded-lg border bg-popover/95 p-1 text-popover-foreground shadow-lg backdrop-blur"
            >
                {isFile ? (
                    <>
                        {sidebarEligible && (
                            <MenuAction
                                icon={<PanelRight className="size-4" />}
                                label="Preview in Artifacts Sidebar"
                                onClick={run(() => ctx.openInSidebar(path))}
                            />
                        )}
                        <MenuAction icon={<AppWindow className="size-4" />} label="Open with default app" onClick={run(() => openWithDefaultApp(path))} />
                        <MenuAction
                            icon={<FolderOpen className="size-4" />}
                            label={isMac ? 'Reveal in Finder' : 'Reveal in File Explorer'}
                            onClick={run(() => revealInFolder(path))}
                        />
                        <MenuAction icon={<Copy className="size-4" />} label="Copy path" onClick={run(() => copyText(path))} />
                    </>
                ) : (
                    <>
                        <MenuAction icon={<Globe className="size-4" />} label="Open in browser" onClick={run(() => openExternalUrl(target))} />
                        <MenuAction icon={<Copy className="size-4" />} label="Copy link" onClick={run(() => copyText(target))} />
                    </>
                )}
            </PopoverContent>
        </Popover>
    );
}

/** A Source row that pops up an action menu (how to open it) on click, mirroring OutputRow. */
function SourceRow({ source, ctx }: { source: ThreadSourceItem; ctx: RowContext }) {
    const [menuOpen, setMenuOpen] = useState(false);
    const isAttachment = source.kind === 'attachment';
    const label = isAttachment ? (source.filename ?? fileBasename(source.url)) : (source.title ?? getHostname(source.url));
    const title = isAttachment ? (source.filename ?? source.url) : source.url;
    const AttachmentIcon = FILE_TYPE_ICONS[getFileResourceKind(source.filename ?? source.url)] ?? FileIcon;
    // Input attachments live in the gallery cache as HTTP URLs; the sidebar previews by
    // filesystem path, so resolve the URL → on-disk path first, then hand it to the sidebar.
    // Only gallery-cache URLs resolve to a stable disk path, so gate the action on that.
    const sidebarEligible = isAttachment && !!ctx.workspaceId && source.url.includes('/api/gallery/cache/');
    const finish = () => {
        setMenuOpen(false);
        ctx.onDone();
    };
    const run = (fn: () => void) => () => {
        fn();
        finish();
    };
    const previewInSidebar = async () => {
        const abs = await workspaceApiClient.resolveAttachmentPath(source.url);
        if (abs) ctx.openInSidebar(abs);
        else openExternalUrl(source.url); // resolution miss (evicted/synced) → fall back to opening it
        finish();
    };

    return (
        <Popover open={menuOpen} onOpenChange={setMenuOpen}>
            <PopoverTrigger asChild>
                <button
                    type="button"
                    title={title}
                    className="flex w-full min-w-0 items-center gap-2.5 rounded-md px-2 py-1.5 text-left transition-colors hover:bg-muted focus:bg-muted focus:outline-none data-[state=open]:bg-muted"
                >
                    {isAttachment ? (
                        source.thumbnailUrl ? (
                            <span className="flex size-7 shrink-0 items-center justify-center overflow-hidden rounded-md bg-muted">
                                <img src={source.thumbnailUrl} alt="" className="size-full object-cover" loading="lazy" draggable={false} />
                            </span>
                        ) : (
                            <span className="flex size-7 shrink-0 items-center justify-center rounded-md bg-muted text-muted-foreground">
                                <AttachmentIcon className="size-4" />
                            </span>
                        )
                    ) : (
                        <span className="flex size-7 shrink-0 items-center justify-center rounded-md bg-muted text-muted-foreground">
                            <GlobeIcon className="size-4" />
                        </span>
                    )}
                    <span className="min-w-0 flex-1 truncate text-sm text-foreground">{label}</span>
                </button>
            </PopoverTrigger>
            <PopoverContent
                side="left"
                align="start"
                sideOffset={6}
                className="z-[130] w-56 rounded-lg border bg-popover/95 p-1 text-popover-foreground shadow-lg backdrop-blur"
            >
                {isAttachment ? (
                    <>
                        {sidebarEligible && (
                            <MenuAction icon={<PanelRight className="size-4" />} label="Preview in Artifacts Sidebar" onClick={previewInSidebar} />
                        )}
                        <MenuAction icon={<AppWindow className="size-4" />} label="Open" onClick={run(() => openExternalUrl(source.url))} />
                        <MenuAction icon={<Copy className="size-4" />} label="Copy link" onClick={run(() => copyText(source.url))} />
                    </>
                ) : (
                    <>
                        <MenuAction icon={<Globe className="size-4" />} label="Open in browser" onClick={run(() => openExternalUrl(source.url))} />
                        <MenuAction icon={<Copy className="size-4" />} label="Copy link" onClick={run(() => copyText(source.url))} />
                    </>
                )}
            </PopoverContent>
        </Popover>
    );
}

export const ThreadResourcesButton = memo(function ThreadResourcesButton({ messages, workspacePath }: ThreadResourcesButtonProps) {
    const [open, setOpen] = useState(false);
    const [showAllOutputs, setShowAllOutputs] = useState(false);
    const [showAllSources, setShowAllSources] = useState(false);
    const { outputs, sources } = useMemo(() => aggregateThreadResources(messages, workspacePath), [messages, workspacePath]);
    const ws = useArtifactWorkspaceContext();
    // Nullable on purpose: this button can render outside an ArtifactPanelProvider.
    const panel = useContext(ArtifactPanelContext);
    const { isMac, windowControlsHidden } = usePlatformContext();
    const isWin98Theme = useIsWin98Theme();

    // Track window width reactively so the button can tell when the artifact sidebar has grown
    // wide enough that the chat-pane gap to its left no longer fits this button.
    const [windowWidth, setWindowWidth] = useState(() => (typeof window !== 'undefined' ? window.innerWidth : 0));
    useEffect(() => {
        const onResize = () => setWindowWidth(window.innerWidth);
        window.addEventListener('resize', onResize);
        return () => window.removeEventListener('resize', onResize);
    }, []);

    const total = outputs.length + sources.length;
    const handleOpenChange = useCallback((next: boolean) => {
        setOpen(next);
        if (!next) {
            setShowAllOutputs(false);
            setShowAllSources(false);
        }
    }, []);
    const close = useCallback(() => setOpen(false), []);

    const openInSidebar = useCallback(
        (path: string) => {
            if (!ws.workspaceId) return;
            // In-workspace files use a relative path (so the file tree highlights them);
            // external files pass their absolute path (previewed via the absolute-path endpoints).
            const rel = toWorkspaceRelative(path, ws.workspacePath);
            // A DIRECTORY has no preview — expand the tree down to it instead
            // (selectFile on a directory rendered an empty pane).
            if (rel !== null && isTreeDirectory(ws.fileTree, rel)) {
                ws.revealPath(rel);
                return;
            }
            ws.setActiveTab('files');
            ws.selectFile(rel ?? path);
            // Auto-collapse the Explorer so the preview gets the full width — the file tree
            // adds nothing here (often empty for external outputs), it's just noise.
            ws.setExplorerCollapsed(true);
            ws.setIsOpen(true);
        },
        [ws]
    );

    const rowCtx = useMemo<RowContext>(
        () => ({ workspacePath: ws.workspacePath, workspaceId: ws.workspaceId, openInSidebar, onDone: close }),
        [ws.workspacePath, ws.workspaceId, openInSidebar, close]
    );

    // Dock placement is STRUCTURAL now: while the workspace dock is open the
    // button portals into the dock header's dedicated flex slot
    // ([data-dock-header-slot], between the tabs and the ×) — a flex child
    // cannot overlap its siblings, which retires the whole
    // measure-the-strip / dodge-into-header machinery (four position
    // formulas that kept finding new ways to land on the tabs: stale
    // measurements on focus toggle, drifted heuristics, state mismatches).
    const sidebarOpen = ws.isOpen;
    const panelOpen = !!panel?.isOpen && (panel?.artifacts.length ?? 0) > 0;
    const [dockSlot, setDockSlot] = useState<HTMLElement | null>(null);
    useEffect(() => {
        if (!sidebarOpen) {
            setDockSlot(null);
            return;
        }
        // The dock's content (and thus the slot) mounts ~50ms after open;
        // retry briefly until it exists.
        let cancelled = false;
        const find = () => {
            if (cancelled) return;
            const el = document.querySelector<HTMLElement>('[data-dock-header-slot]');
            if (el) setDockSlot(el);
            else setTimeout(find, 120);
        };
        find();
        return () => {
            cancelled = true;
        };
    }, [sidebarOpen]);

    // The title bar's Agent Crew pill shares the window's top-right with this
    // button when no dock is open — measure the pill and shift left of it
    // when we'd collide. Polled cheaply because the pill appears/disappears
    // with crew state, which this component has no other signal for.
    const [crewRect, setCrewRect] = useState<{ left: number; right: number } | null>(null);
    useEffect(() => {
        const measure = () => {
            const r = document.querySelector('[data-crew-pill]')?.getBoundingClientRect();
            setCrewRect(prev => {
                const next = r && r.width > 0 ? { left: r.left, right: r.right } : null;
                if (!prev && !next) return prev;
                if (prev && next && Math.abs(prev.left - next.left) < 1 && Math.abs(prev.right - next.right) < 1) return prev;
                return next;
            });
        };
        measure();
        const timer = setInterval(measure, 1500);
        window.addEventListener('resize', measure);
        return () => {
            clearInterval(timer);
            window.removeEventListener('resize', measure);
        };
    }, []);

    if (total === 0) return null;

    // Window-anchored position for the no-dock state. The legacy artifact
    // panel (mermaid/code expand) has no header slot — just sit left of it
    // using its context width.
    const panelReserve = panelOpen ? (panel?.width ?? 0) + 12 : 0;
    // A hidden Windows/Linux control cluster (tiling compositors) leaves the
    // corner as bare as macOS's (Discord: Alex on Omarchy).
    let rightPx = (isWin98Theme ? (isMac ? 66 : 116) : isMac || windowControlsHidden ? 4 : 116) + panelReserve;
    // Crew-pill collision: our button box sits at [rightPx+8, rightPx+36] from
    // the right edge. If it intersects the measured pill, park just left of
    // the pill with an 8px gap.
    if (crewRect) {
        const btnLeftX = windowWidth - (rightPx + 36);
        const btnRightX = windowWidth - (rightPx + 8);
        if (btnRightX > crewRect.left - 8 && btnLeftX < crewRect.right + 8) {
            rightPx = windowWidth - crewRect.left + 8;
        }
    }

    const popover = (
        <Popover open={open} onOpenChange={handleOpenChange}>
            <PopoverTrigger asChild>
                <button
                    type="button"
                    aria-label="Outputs & Sources"
                    title="Outputs & Sources"
                    className={cn(
                        'relative flex h-7 w-7 items-center justify-center rounded-md text-muted-foreground transition-colors',
                        'opacity-60 hover:bg-muted/60 hover:opacity-100 data-[state=open]:bg-muted/60 data-[state=open]:opacity-100'
                    )}
                >
                    <ListTree size={15} />
                    <span className="absolute -right-0.5 -top-0.5 min-w-[14px] rounded-full bg-primary/80 px-1 text-[9px] font-semibold leading-[14px] text-primary-foreground">
                        {total}
                    </span>
                </button>
            </PopoverTrigger>
            <PopoverContent
                align="end"
                sideOffset={8}
                className="z-[120] max-h-[70vh] w-72 overflow-y-auto rounded-xl border bg-popover/95 p-1.5 text-popover-foreground shadow-lg backdrop-blur"
            >
                {outputs.length > 0 && (
                    <>
                        <SectionLabel>{i18n.t('threadResources.outputs')}</SectionLabel>
                        {(showAllOutputs ? outputs : outputs.slice(0, SECTION_LIMIT)).map((r, i) => (
                            <OutputRow key={`${r.path ?? r.target}-${i}`} resource={r} ctx={rowCtx} />
                        ))}
                        {outputs.length > SECTION_LIMIT && (
                            <ShowMoreButton
                                expanded={showAllOutputs}
                                hiddenCount={outputs.length - SECTION_LIMIT}
                                onToggle={() => setShowAllOutputs(v => !v)}
                            />
                        )}
                    </>
                )}
                {sources.length > 0 && (
                    <>
                        <SectionLabel>{i18n.t('threadResources.sources')}</SectionLabel>
                        {(showAllSources ? sources : sources.slice(0, SECTION_LIMIT)).map((s, i) => (
                            <SourceRow key={`${s.url}-${i}`} source={s} ctx={rowCtx} />
                        ))}
                        {sources.length > SECTION_LIMIT && (
                            <ShowMoreButton
                                expanded={showAllSources}
                                hiddenCount={sources.length - SECTION_LIMIT}
                                onToggle={() => setShowAllSources(v => !v)}
                            />
                        )}
                    </>
                )}
            </PopoverContent>
        </Popover>
    );

    // Docked state: a real flex sibling inside the dock header — structurally
    // incapable of overlapping the tabs or the ×. While the slot mounts
    // (~50ms after open) render nothing rather than something misplaced.
    if (sidebarOpen) {
        if (!dockSlot) return null;
        return createPortal(
            <div className="flex items-center pr-1" style={{ WebkitAppRegion: 'no-drag' } as React.CSSProperties}>
                {popover}
            </div>,
            dockSlot
        );
    }

    return createPortal(
        <div
            className="fixed top-1 z-[100] flex h-12 items-center pointer-events-none"
            style={{
                right: rightPx,
                paddingRight: '8px',
                transition: panel?.isResizing ? 'none' : 'right 300ms ease-out',
            }}
        >
            <div className="pointer-events-auto" style={{ WebkitAppRegion: 'no-drag' } as React.CSSProperties}>
                {popover}
            </div>
        </div>,
        document.body
    );
});
