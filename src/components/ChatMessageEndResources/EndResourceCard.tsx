import { memo, useCallback, useContext, useMemo, useState } from 'react';
import { ChevronDown, Check, FolderOpen, Copy, ExternalLink, PanelRight } from 'lucide-react';
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover';
import { useI18n } from '@/hooks';
import { cn } from '@/lib/utils';
import { ArtifactWorkspaceContext } from '@/contexts/artifactWorkspaceContextDef';
import type { FileTreeNode } from '@/contexts/artifactWorkspaceContextDef';
import type { AssistantEndResource } from '../../../electron/database-schema';
import { fileBasename, fileExtensionLabel, getFileResourceKind } from './fileResourceKind';
import { FileIcon, FILE_TYPE_ICONS, GlobeIcon } from './fileTypeIcons';
import { classifyResourceLocation, type ResourceLocation } from './resourceLocation';

interface EndResourceCardProps {
    resource: AssistantEndResource;
    /** Workspace root used to tag the card as project/temp/global. */
    workspacePath?: string | null;
}

// One neutral "glass" pill for every location — the only colour is a single
// status dot, so the tag reads as quiet metadata, never a rainbow of blocks.
// The pill itself uses adaptive tokens (foreground tint + border) so it works
// in both light and dark modes.
const LOCATION_DOT: Record<ResourceLocation, { i18nKey: string; dot: string }> = {
    project: { i18nKey: 'chat.endResource.locationProject', dot: 'bg-blue-500' },
    temp: { i18nKey: 'chat.endResource.locationTemp', dot: 'bg-amber-500' },
    global: { i18nKey: 'chat.endResource.locationGlobal', dot: 'bg-violet-500' },
};

function LocationBadge({ location }: { location: ResourceLocation }) {
    const { t } = useI18n();
    const { i18nKey, dot } = LOCATION_DOT[location];
    return (
        <span className="inline-flex shrink-0 items-center gap-1.5 rounded-full border border-border bg-foreground/[0.04] px-2 py-[3px] text-[10px] font-medium leading-none text-muted-foreground">
            <span className={cn('size-1.5 rounded-full', dot)} aria-hidden />
            {t(i18nKey)}
        </span>
    );
}

function normalizePath(p: string): string {
    return p.replace(/\\/g, '/').replace(/\/+$/, '');
}

/** Look up a workspace-relative path in the loaded file tree (node.path is workspace-relative). */
function findTreeNodeType(nodes: FileTreeNode[], relPath: string): 'file' | 'directory' | null {
    for (const node of nodes) {
        if (node.path === relPath) return node.type;
        if (node.children && relPath.startsWith(`${node.path}/`)) {
            const found = findTreeNodeType(node.children, relPath);
            if (found) return found;
        }
    }
    return null;
}

function copyToClipboard(text: string) {
    if (window.electronClipboard?.writeText) {
        window.electronClipboard.writeText(text).catch(() => {});
        return;
    }
    if (navigator.clipboard?.writeText) {
        navigator.clipboard.writeText(text).catch(() => {});
    }
}

function FileResourceCard({ resource, workspacePath }: { resource: AssistantEndResource & { type: 'file' }; workspacePath: string | null }) {
    const { t } = useI18n();
    const [open, setOpen] = useState(false);
    const [copied, setCopied] = useState(false);
    // Null-safe: this card can render outside a workspace (e.g. shared conversation view), so we
    // read the context directly rather than via the throwing hook and only offer the sidebar
    // action when there's actually a workspace to open it in.
    const workspaceCtx = useContext(ArtifactWorkspaceContext);
    const canReviewInSidebar = !!workspaceCtx?.workspaceId;

    const path = resource.path ?? '';
    const filename = resource.title ?? fileBasename(path);
    const ext = fileExtensionLabel(path);
    const kind = useMemo(() => getFileResourceKind(path), [path]);
    const location = useMemo(() => classifyResourceLocation(path, workspacePath), [path, workspacePath]);

    // A resource can point at a directory (e.g. a whole built project). Detected from the
    // workspace root and the loaded file tree — no filesystem access from the renderer.
    const isDirectory = useMemo(() => {
        if (!path) return false;
        const wsPath = workspaceCtx?.workspacePath ?? workspacePath;
        if (!wsPath) return false;
        const norm = normalizePath(path);
        const ws = normalizePath(wsPath);
        if (norm === ws) return true;
        if (workspaceCtx && norm.startsWith(`${ws}/`)) {
            return findTreeNodeType(workspaceCtx.fileTree, norm.slice(ws.length + 1)) === 'directory';
        }
        return false;
    }, [path, workspaceCtx, workspacePath]);

    const Icon = isDirectory ? FILE_TYPE_ICONS.folder : (FILE_TYPE_ICONS[kind] ?? FileIcon);

    const subtitle = useMemo(() => {
        // A model-extracted one-line description ("数据清洗后的最终报告") beats any
        // derived label — the icon + extension already convey the file type.
        if (resource.description) return resource.description;
        // Documents get a typed subtitle ("Document · DOCX"); everything else
        // falls back to the parent directory — that's more useful for code/configs
        // than just the bare extension.
        if (ext) {
            switch (kind) {
                case 'artifactDocument':
                case 'document':
                case 'pdf':
                    return t('chat.endResource.documentFileType', { extension: ext });
                case 'spreadsheet':
                    return t('chat.endResource.spreadsheetFileType', { extension: ext });
                case 'presentation':
                    return t('chat.endResource.presentationFileType', { extension: ext });
                case 'image':
                    return t('chat.endResource.imageFileType', { extension: ext });
                case 'folder':
                    return t('chat.endResource.archiveFileType', { extension: ext });
                default:
                    break;
            }
        }
        // Fallback: parent directory of the file
        if (path) {
            const idx = Math.max(path.lastIndexOf('/'), path.lastIndexOf('\\'));
            if (idx > 0) return path.slice(0, idx);
        }
        return null;
    }, [resource.description, ext, kind, path, t]);

    // Open in the OS default app (the previous default — now a secondary action in the menu).
    const openExternally = useCallback(() => {
        if (!path) return;
        window.systemFile?.openInPreview?.(path).catch(() => {});
        setOpen(false);
    }, [path]);

    const revealInFolder = useCallback(() => {
        if (!path) return;
        window.systemFile?.showItemInFolder?.(path).catch(() => {});
        setOpen(false);
    }, [path]);

    // Open the file in the Artifact Sidebar's Files preview. selectFile handles absolute paths
    // outside the workspace too (isExternalFile), so project/temp/global all preview. The file
    // Explorer starts collapsed so the preview gets the full sidebar width.
    // Directories "open" as the file tree instead — expanding the explorer rather than
    // selecting them as a file, which would only render an empty preview.
    const openInSidebar = useCallback(() => {
        if (!path || !workspaceCtx) return;
        workspaceCtx.setIsOpen(true);
        workspaceCtx.setActiveTab('files');
        if (isDirectory) {
            workspaceCtx.setExplorerCollapsed(false);
        } else {
            workspaceCtx.setExplorerCollapsed(true);
            workspaceCtx.selectFile(path);
        }
        setOpen(false);
    }, [path, workspaceCtx, isDirectory]);

    // Default action (whole-card click + the "Open" button): preview in the sidebar when there's
    // a workspace, otherwise fall back to the OS default app.
    const openDefault = useCallback(() => {
        if (canReviewInSidebar) openInSidebar();
        else openExternally();
    }, [canReviewInSidebar, openInSidebar, openExternally]);

    const handleCopyPath = useCallback(() => {
        if (!path) return;
        copyToClipboard(path);
        setCopied(true);
        // Don't close immediately — give visual confirmation, then close.
        window.setTimeout(() => {
            setCopied(false);
            setOpen(false);
        }, 800);
    }, [path]);

    const ariaLabel = t('chat.endResource.openResource', { filename });

    return (
        <div className="group/end-resource relative overflow-hidden rounded-xl border border-border bg-card/50 shadow-sm">
            {/* Whole-card overlay button — click anywhere = open default */}
            <button
                type="button"
                aria-label={ariaLabel}
                onClick={openDefault}
                className="absolute inset-0 cursor-pointer bg-transparent transition-colors group-hover/end-resource:bg-muted/40 focus-visible:outline-none focus-visible:ring-1 focus-visible:ring-ring focus-visible:ring-inset"
            />

            {/* Card content — pointer-events-none so clicks fall through to overlay */}
            <div className="pointer-events-none relative z-10 flex min-w-0 items-center gap-3 px-3 py-3">
                <span className="flex size-10 shrink-0 items-center justify-center rounded-lg bg-muted text-muted-foreground">
                    <Icon className="size-6" />
                </span>
                <div className="flex min-w-0 flex-1 flex-col text-left">
                    <span className="flex min-w-0 items-center gap-2">
                        <span className="truncate text-sm font-medium text-foreground" title={path || filename}>
                            {filename}
                        </span>
                        {location && <LocationBadge location={location} />}
                    </span>
                    {subtitle && <span className="truncate text-xs text-muted-foreground">{subtitle}</span>}
                </div>

                {/* Trailing split-button — pointer-events-auto re-enables clicks */}
                <div className="pointer-events-auto flex shrink-0 items-stretch self-center overflow-hidden rounded-md border border-border bg-card text-xs">
                    <button
                        type="button"
                        onClick={openDefault}
                        className="px-3 py-1.5 font-medium text-foreground transition-colors hover:bg-muted/60 focus-visible:outline-none focus-visible:bg-muted/60"
                    >
                        {t('chat.endResource.open')}
                    </button>
                    <Popover open={open} onOpenChange={setOpen}>
                        <PopoverTrigger asChild>
                            <button
                                type="button"
                                aria-label={t('chat.endResource.openMenuLabel')}
                                className="flex items-center border-l border-border px-1.5 transition-colors hover:bg-muted/60 focus-visible:outline-none focus-visible:bg-muted/60 data-[state=open]:bg-muted/60"
                            >
                                <ChevronDown className="size-3.5 text-muted-foreground" />
                            </button>
                        </PopoverTrigger>
                        <PopoverContent
                            align="end"
                            sideOffset={6}
                            className="z-50 w-52 overflow-hidden rounded-md border bg-popover p-1 text-popover-foreground shadow-md"
                        >
                            {canReviewInSidebar && (
                                <button
                                    type="button"
                                    onClick={openInSidebar}
                                    className="flex w-full items-center gap-2 rounded-sm px-2 py-1.5 text-left text-sm hover:bg-muted focus:bg-muted focus:outline-none"
                                >
                                    <PanelRight className="size-4 shrink-0 text-muted-foreground" />
                                    <span>{t('chat.endResource.reviewInSidebar')}</span>
                                </button>
                            )}
                            <button
                                type="button"
                                onClick={openExternally}
                                className="flex w-full items-center gap-2 rounded-sm px-2 py-1.5 text-left text-sm hover:bg-muted focus:bg-muted focus:outline-none"
                            >
                                <ExternalLink className="size-4 shrink-0 text-muted-foreground" />
                                <span>{t('chat.endResource.openInApp')}</span>
                            </button>
                            <button
                                type="button"
                                onClick={revealInFolder}
                                className="flex w-full items-center gap-2 rounded-sm px-2 py-1.5 text-left text-sm hover:bg-muted focus:bg-muted focus:outline-none"
                            >
                                <FolderOpen className="size-4 shrink-0 text-muted-foreground" />
                                <span>{t('chat.endResource.revealInFolder')}</span>
                            </button>
                            <button
                                type="button"
                                onClick={handleCopyPath}
                                className="flex w-full items-center gap-2 rounded-sm px-2 py-1.5 text-left text-sm hover:bg-muted focus:bg-muted focus:outline-none"
                            >
                                {copied ? (
                                    <Check className="size-4 shrink-0 text-muted-foreground" />
                                ) : (
                                    <Copy className="size-4 shrink-0 text-muted-foreground" />
                                )}
                                <span>{copied ? t('chat.endResource.pathCopied') : t('chat.endResource.copyPath')}</span>
                            </button>
                        </PopoverContent>
                    </Popover>
                </div>
            </div>
        </div>
    );
}

function WebsiteResourceCard({ resource }: { resource: AssistantEndResource & { type: 'website' } }) {
    const { t } = useI18n();
    const url = resource.target ?? '';
    const title = resource.title ?? url;

    const openDefault = useCallback(() => {
        if (!url) return;
        if (url.startsWith('http://') || url.startsWith('https://')) {
            window.systemFile?.openExternal?.(url).catch(() => {});
        } else {
            // Local file path masquerading as website (e.g. preview HTML)
            window.systemFile?.openInPreview?.(url).catch(() => {});
        }
    }, [url]);

    const handleCopy = useCallback(() => {
        if (!url) return;
        copyToClipboard(url);
    }, [url]);

    const ariaLabel = t('chat.endResource.openResource', { filename: title });

    return (
        <div className="group/end-resource relative overflow-hidden rounded-xl border border-border bg-card/50 shadow-sm">
            <button
                type="button"
                aria-label={ariaLabel}
                onClick={openDefault}
                className="absolute inset-0 cursor-pointer bg-transparent transition-colors group-hover/end-resource:bg-muted/40 focus-visible:outline-none focus-visible:ring-1 focus-visible:ring-ring focus-visible:ring-inset"
            />
            <div className="pointer-events-none relative z-10 flex min-w-0 items-center gap-3 px-3 py-3">
                <span className="flex size-10 shrink-0 items-center justify-center rounded-lg bg-muted text-muted-foreground">
                    <GlobeIcon className="size-6" />
                </span>
                <div className="flex min-w-0 flex-1 flex-col text-left">
                    <span className="truncate text-sm font-medium text-foreground" title={url}>
                        {title}
                    </span>
                    <span className="truncate text-xs text-muted-foreground">{resource.description ?? t('chat.endResource.websiteSubtitle')}</span>
                </div>
                <div className="pointer-events-auto flex shrink-0 items-stretch self-center overflow-hidden rounded-md border border-border bg-card text-xs">
                    <button
                        type="button"
                        onClick={openDefault}
                        className="px-3 py-1.5 font-medium text-foreground transition-colors hover:bg-muted/60 focus-visible:outline-none focus-visible:bg-muted/60"
                    >
                        {t('chat.endResource.open')}
                    </button>
                    <button
                        type="button"
                        aria-label={t('chat.endResource.copyLink')}
                        onClick={handleCopy}
                        className={cn(
                            'flex items-center border-l border-border px-2 transition-colors hover:bg-muted/60',
                            'focus-visible:outline-none focus-visible:bg-muted/60'
                        )}
                    >
                        <Copy className="size-3.5 text-muted-foreground" />
                    </button>
                </div>
            </div>
        </div>
    );
}

export const EndResourceCard = memo(function EndResourceCard({ resource, workspacePath = null }: EndResourceCardProps) {
    if (resource.type === 'website') {
        return <WebsiteResourceCard resource={resource as AssistantEndResource & { type: 'website' }} />;
    }
    if (!resource.path) return null;
    return <FileResourceCard resource={resource as AssistantEndResource & { type: 'file' }} workspacePath={workspacePath} />;
});
