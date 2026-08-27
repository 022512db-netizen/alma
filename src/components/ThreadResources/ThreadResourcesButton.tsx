import { memo, useCallback, useContext, useEffect, useLayoutEffect, useMemo, useState } from 'react';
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
import { useSidebarContext } from '@/contexts/useSidebarContext';
import { workspaceApiClient } from '@/services/workspaceApiClient';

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
function toWorkspaceRelative(absPath: string, workspacePath: string | null): string | null {
    if (!workspacePath) return null;
    const norm = (p: string) => p.replace(/\\/g, '/').replace(/\/+$/, '');
    const a = norm(absPath);
    const base = norm(workspacePath);
    if (a === base) return null;
    return a.startsWith(`${base}/`) ? a.slice(base.length + 1) : null;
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
                        <MenuAction icon={<FolderOpen className="size-4" />} label="Reveal in Finder" onClick={run(() => revealInFolder(path))} />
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
    const { isMac } = usePlatformContext();
    const isWin98Theme = useIsWin98Theme();
    const { collapsed: mainSidebarCollapsed, width: mainSidebarWidth } = useSidebarContext();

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

    // When a right dock is open it occupies the window's right edge, so move this button
    // to the top-right of the chat pane (just left of the dock) instead of letting it
    // overlap the dock's header. When closed, it sits at the window's top-right. Two
    // docks can claim that edge: the workspace artifact sidebar and the artifact panel
    // (inline mermaid/code expand) — dodge whichever is wider.
    const sidebarOpen = ws.isOpen && !!ws.workspaceId;
    const panelOpen = !!panel?.isOpen && (panel?.artifacts.length ?? 0) > 0;
    const dockOpen = sidebarOpen || panelOpen;
    // Context width is what the dock ASKS for; flex can shrink the rendered dock well below
    // it on narrow windows, which would strand this button far left of the dock's real edge.
    // Measure the real top-strip geometry instead: the dock's left edge, the leftmost of the
    // dock's own header buttons (the safe landing spot when dodging INTO the header — the
    // artifact panel's header has ~5 buttons, far wider than the sidebar's lone ×), and the
    // title-bar breadcrumb (centred in the chat pane; a narrow pane pushes it under this
    // button's usual spot).
    const contextDockWidth = Math.max(sidebarOpen ? ws.width : 0, panelOpen ? (panel?.width ?? 0) : 0);
    const [strip, setStrip] = useState<{ dockLeft: number | null; dockHeaderLeft: number | null; crumbLeft: number | null; crumbRight: number | null }>({
        dockLeft: null,
        dockHeaderLeft: null,
        crumbLeft: null,
        crumbRight: null,
    });
    // The title bar's Agent Crew pill and this button both dodge the window
    // controls into the same right-offset slot on Windows/Linux (and under the
    // retro themes), so the pill's count badge landed on top of this button
    // (reported overlap). Measure the pill and shift left of it when we'd
    // collide. Polled cheaply because the pill appears/disappears with crew
    // state, which this component has no other signal for.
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
    useLayoutEffect(() => {
        if (!dockOpen) {
            setStrip({ dockLeft: null, dockHeaderLeft: null, crumbLeft: null, crumbRight: null });
            return;
        }
        const measure = () => {
            let dockLeft: number | null = null;
            let dockHeaderLeft: number | null = null;
            document.querySelectorAll('[data-right-dock]').forEach(el => {
                const r = el.getBoundingClientRect();
                if (r.width <= 40) return;
                dockLeft = dockLeft === null ? r.left : Math.min(dockLeft, r.left);
                // The landing anchor when dodging INTO the header is the dock's
                // RIGHT-EDGE control cluster (the workspace dock's ×, the artifact
                // panel's ~5-button group) — NOT every button in the top 48px band:
                // the workspace dock's TAB strip (Files/Changes/…/Tools) lives in
                // that same band, and taking min-left over all of them parked this
                // button on top of the tabs (user screenshots: ghost over the
                // Browser tab / floating mid-header). Only buttons within 160px of
                // the dock's right edge count as that cluster.
                el.querySelectorAll('button').forEach(b => {
                    const br = b.getBoundingClientRect();
                    if (br.width > 0 && br.top < 48 && br.right > r.right - 160) {
                        dockHeaderLeft = dockHeaderLeft === null ? br.left : Math.min(dockHeaderLeft, br.left);
                    }
                });
            });
            const crumb = document.querySelector('[data-thread-breadcrumb]')?.getBoundingClientRect() ?? null;
            setStrip({
                dockLeft,
                dockHeaderLeft,
                crumbLeft: crumb && crumb.width > 0 ? crumb.left : null,
                crumbRight: crumb && crumb.width > 0 ? crumb.right : null,
            });
        };
        measure();
        // The dock animates its width over ~300ms on open; the immediate measurement above
        // catches mid-animation, so re-measure once the width has settled. Drag-resizes need
        // no delay: contextDockWidth updates every frame and re-fires this effect.
        const settle = setTimeout(measure, 350);
        return () => clearTimeout(settle);
    }, [dockOpen, contextDockWidth, windowWidth, ws.isResizing, panel?.isResizing]);
    const dockLeftEdge = strip.dockLeft ?? windowWidth - contextDockWidth;

    if (total === 0) return null;

    // "Just left of the dock" only works when there's a real chat-pane gap there. Two things
    // can already occupy that gap: the floating chrome buttons (collapse / search / new-chat)
    // trailing the main sidebar's right edge (or floating top-left when it's collapsed), and
    // the title-bar breadcrumb centred in the chat pane. If the usual spot would land on
    // either, dodge INTO the dock header's empty middle instead — just left of the dock's own
    // header buttons (measured, because the artifact panel's header row is ~5 buttons wide
    // while the workspace sidebar's is a lone ×).
    const chromeRightEdge = mainSidebarCollapsed ? (isMac ? 74 : 0) + 108 : mainSidebarWidth + 8;
    const normalRight = windowWidth - dockLeftEdge + 8;
    // The wrapper carries 8px paddingRight, so the button's box sits at [right+8, right+36].
    const btnRightX = windowWidth - normalRight - 8;
    const btnLeftX = btnRightX - 28;
    const chromeCollide = btnLeftX < chromeRightEdge + 8;
    const crumbCollide = strip.crumbLeft !== null && strip.crumbRight !== null && btnLeftX < strip.crumbRight + 8 && btnRightX > strip.crumbLeft - 8;
    const dodgeIntoHeader = dockOpen && (chromeCollide || crumbCollide);
    // Fallback 62px ≈ the workspace sidebar's lone × (right:12–40) plus this button's badge.
    const dodgeRight = strip.dockHeaderLeft !== null ? windowWidth - strip.dockHeaderLeft : 62;

    // win98 theme: the navy title band spans the full window (over the dock
    // too) and the themed min/max/close cluster occupies the top-right corner,
    // so this button always sits snug against that cluster — dock or no dock.
    let rightPx = isWin98Theme ? (isMac ? 66 : 116) : !dockOpen ? (isMac ? 4 : 116) : dodgeIntoHeader ? dodgeRight : normalRight;
    // Crew-pill collision: our button box sits at [rightPx+8, rightPx+36] from
    // the right edge (viewport-left coords: [windowWidth-rightPx-36,
    // windowWidth-rightPx-8]). If it intersects the measured pill, park just
    // left of the pill with an 8px gap.
    if (crewRect) {
        const btnLeftX = windowWidth - (rightPx + 36);
        const btnRightX = windowWidth - (rightPx + 8);
        if (btnRightX > crewRect.left - 8 && btnLeftX < crewRect.right + 8) {
            rightPx = windowWidth - crewRect.left + 8;
        }
    }

    return createPortal(
        <div
            className="fixed top-1 z-[100] flex h-12 items-center pointer-events-none"
            style={{
                right: rightPx,
                paddingRight: '8px',
                // Slide in lock-step with the sidebar's width animation (300ms ease-out),
                // but track it instantly while the user drags the resize handle.
                transition: ws.isResizing || panel?.isResizing ? 'none' : 'right 300ms ease-out',
            }}
        >
            <div className="pointer-events-auto" style={{ WebkitAppRegion: 'no-drag' } as React.CSSProperties}>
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
            </div>
        </div>,
        document.body
    );
});
