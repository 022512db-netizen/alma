import { forwardRef, memo, useCallback, useContext, useMemo, type ButtonHTMLAttributes, type ReactNode } from 'react';
import { FolderOpen, Copy, ExternalLink, PanelRight, ArrowUpRight, Download } from 'lucide-react';
import { toast } from 'sonner';
import { ContextMenu, ContextMenuContent, ContextMenuItem, ContextMenuSeparator, ContextMenuTrigger } from '@/components/ui/context-menu';
import { useI18n } from '@/hooks';
import { cn } from '@/lib/utils';
import { workspaceRelativePath } from '@/lib/workspaceRelativePath';
import { ArtifactWorkspaceContext } from '@/contexts/artifactWorkspaceContextDef';
import { usePlatformContext } from '@/contexts/usePlatformContext';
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
        <span className="inline-flex shrink-0 items-center gap-1 rounded-full border border-border bg-foreground/[0.04] px-1.5 py-[2px] text-[9px] font-medium leading-none text-muted-foreground">
            <span className={cn('size-1.5 rounded-full', dot)} aria-hidden />
            {t(i18nKey)}
        </span>
    );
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

// Shared compact shell: whole-card left-click opens the default action, right-click
// surfaces the context menu. forwardRef + {...rest} are required so Radix's
// ContextMenuTrigger `asChild` Slot can inject its ref and onContextMenu/pointer
// handlers onto the underlying <button> — without them, right-click wouldn't open.
type CardShellProps = {
    icon: ReactNode;
    title: string;
    titleAttr?: string;
    badge?: ReactNode;
    subtitle?: ReactNode;
    ariaLabel: string;
    onOpen: () => void;
    /** When set, the trailing arrow is its own target (e.g. open in the default app while the card previews in the sidebar). */
    onArrowClick?: () => void;
    arrowLabel?: string;
} & Omit<ButtonHTMLAttributes<HTMLButtonElement>, 'title'>;

const CardShell = forwardRef<HTMLButtonElement, CardShellProps>(function CardShell(
    { icon, title, titleAttr, badge, subtitle, ariaLabel, onOpen, onArrowClick, arrowLabel, ...rest },
    ref
) {
    return (
        <button
            ref={ref}
            type="button"
            aria-label={ariaLabel}
            onClick={onOpen}
            className={cn(
                'group/end-resource relative flex w-full min-w-0 items-center gap-2.5 overflow-hidden rounded-lg',
                'border border-border bg-card/50 px-2.5 py-2 text-left shadow-sm transition-colors',
                'hover:bg-muted/50 focus-visible:outline-none focus-visible:ring-1 focus-visible:ring-ring focus-visible:ring-inset'
            )}
            {...rest}
        >
            <span className="flex size-8 shrink-0 items-center justify-center rounded-md bg-muted text-muted-foreground">{icon}</span>
            <span className="flex min-w-0 flex-1 flex-col">
                <span className="flex min-w-0 items-center gap-1.5">
                    <span className="truncate text-[13px] font-medium leading-tight text-foreground" title={titleAttr}>
                        {title}
                    </span>
                    {badge}
                </span>
                {subtitle && <span className="mt-0.5 truncate text-[11px] leading-tight text-muted-foreground">{subtitle}</span>}
            </span>
            {onArrowClick ? (
                // A <span role="button"> because a <button> may not nest inside the card's <button>.
                <span
                    role="button"
                    tabIndex={0}
                    title={arrowLabel}
                    aria-label={arrowLabel}
                    onClick={e => {
                        e.stopPropagation();
                        onArrowClick();
                    }}
                    onKeyDown={e => {
                        if (e.key !== 'Enter' && e.key !== ' ') return;
                        e.preventDefault();
                        e.stopPropagation();
                        onArrowClick();
                    }}
                    className={cn(
                        '-mr-1 flex size-7 shrink-0 items-center justify-center rounded-md text-muted-foreground/40 transition-colors',
                        'group-hover/end-resource:text-muted-foreground hover:!text-foreground hover:bg-foreground/[0.06]',
                        'focus-visible:outline-none focus-visible:ring-1 focus-visible:ring-ring'
                    )}
                >
                    <ArrowUpRight className="size-4" aria-hidden />
                </span>
            ) : (
                <ArrowUpRight
                    className="size-4 shrink-0 text-muted-foreground/40 transition-colors group-hover/end-resource:text-muted-foreground"
                    aria-hidden
                />
            )}
        </button>
    );
});

function FileResourceCard({ resource, workspacePath }: { resource: AssistantEndResource & { type: 'file' }; workspacePath: string | null }) {
    const { t } = useI18n();
    const { platform } = usePlatformContext();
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
    const workspaceRelPath = useMemo(() => {
        if (!path) return null;
        return workspaceRelativePath(path, workspaceCtx?.workspacePath ?? workspacePath);
    }, [path, workspaceCtx, workspacePath]);

    const isDirectory = useMemo(() => {
        if (workspaceRelPath === '') return true; // the workspace root itself
        if (workspaceRelPath && workspaceCtx) {
            return findTreeNodeType(workspaceCtx.fileTree, workspaceRelPath) === 'directory';
        }
        return false;
    }, [workspaceRelPath, workspaceCtx]);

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

    // Open in the OS default app.
    const openExternally = useCallback(() => {
        if (!path) return;
        window.systemFile?.openInPreview?.(path).catch(error => {
            if (platform === 'connected') toast.error(error instanceof Error ? error.message : String(error));
        });
    }, [path, platform]);

    const revealInFolder = useCallback(() => {
        if (!path) return;
        window.systemFile?.showItemInFolder?.(path).catch(() => {});
    }, [path]);

    // Open the file in the Artifact Sidebar's Files preview. selectFile handles absolute paths
    // outside the workspace too (isExternalFile), so project/temp/global all preview. The file
    // Explorer starts collapsed so the preview gets the full sidebar width.
    // Directories "open" as the file tree instead — expanding the explorer rather than
    // selecting them as a file, which would only render an empty preview.
    const openInSidebar = useCallback(() => {
        if (!path || !workspaceCtx) return;
        if (isDirectory) {
            // Expand the tree down to the directory — just opening the Files
            // tab left the tree visibly untouched (user report).
            workspaceCtx.revealPath(workspaceRelPath ?? '');
            return;
        }
        workspaceCtx.setIsOpen(true);
        workspaceCtx.setActiveTab('files');
        workspaceCtx.setExplorerCollapsed(true);
        // A project file opens by its workspace path (not as an "External" file).
        workspaceCtx.selectFile(workspaceRelPath || path);
    }, [path, workspaceCtx, isDirectory, workspaceRelPath]);

    // Default action (whole-card click): preview in the sidebar when there's a workspace,
    // otherwise fall back to the OS default app.
    const openDefault = useCallback(() => {
        if (canReviewInSidebar) openInSidebar();
        else openExternally();
    }, [canReviewInSidebar, openInSidebar, openExternally]);

    const handleCopyPath = useCallback(() => {
        if (!path) return;
        copyToClipboard(path);
        toast.success(t('chat.endResource.pathCopied'));
    }, [path, t]);

    // "Finder" is macOS-only vocabulary — Windows/Linux say File Explorer
    // (user report: zh "在访达中显示" shown on Windows).
    const revealLabel = platform === 'darwin' ? t('chat.endResource.revealInFolder') : t('chat.endResource.revealInExplorer');

    const ariaLabel = t('chat.endResource.openResource', { filename });

    return (
        <ContextMenu>
            <ContextMenuTrigger asChild>
                <CardShell
                    icon={<Icon className="size-[18px]" />}
                    title={filename}
                    titleAttr={path || filename}
                    badge={location ? <LocationBadge location={location} /> : undefined}
                    subtitle={subtitle}
                    ariaLabel={ariaLabel}
                    onOpen={openDefault}
                    onArrowClick={canReviewInSidebar && platform !== 'connected' ? openExternally : undefined}
                    arrowLabel={t('chat.endResource.openInApp')}
                />
            </ContextMenuTrigger>
            <ContextMenuContent className="w-52">
                {canReviewInSidebar && (
                    <ContextMenuItem onClick={openInSidebar} className="gap-2">
                        <PanelRight className="size-4 shrink-0 text-muted-foreground" />
                        <span>{t('chat.endResource.reviewInSidebar')}</span>
                    </ContextMenuItem>
                )}
                <ContextMenuItem onClick={openExternally} className="gap-2">
                    {platform === 'connected' ? (
                        <Download className="size-4 shrink-0 text-muted-foreground" />
                    ) : (
                        <ExternalLink className="size-4 shrink-0 text-muted-foreground" />
                    )}
                    <span>{t(platform === 'connected' ? 'remoteHandoff.download' : 'chat.endResource.openInApp')}</span>
                </ContextMenuItem>
                {platform !== 'connected' && (
                    <ContextMenuItem onClick={revealInFolder} className="gap-2">
                        <FolderOpen className="size-4 shrink-0 text-muted-foreground" />
                        <span>{revealLabel}</span>
                    </ContextMenuItem>
                )}
                <ContextMenuSeparator />
                <ContextMenuItem onClick={handleCopyPath} className="gap-2">
                    <Copy className="size-4 shrink-0 text-muted-foreground" />
                    <span>{t('chat.endResource.copyPath')}</span>
                </ContextMenuItem>
            </ContextMenuContent>
        </ContextMenu>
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
        toast.success(t('chat.endResource.linkCopied'));
    }, [url, t]);

    const ariaLabel = t('chat.endResource.openResource', { filename: title });

    return (
        <ContextMenu>
            <ContextMenuTrigger asChild>
                <CardShell
                    icon={<GlobeIcon className="size-[18px]" />}
                    title={title}
                    titleAttr={url}
                    subtitle={resource.description ?? t('chat.endResource.websiteSubtitle')}
                    ariaLabel={ariaLabel}
                    onOpen={openDefault}
                />
            </ContextMenuTrigger>
            <ContextMenuContent className="w-52">
                <ContextMenuItem onClick={openDefault} className="gap-2">
                    <ExternalLink className="size-4 shrink-0 text-muted-foreground" />
                    <span>{t('chat.endResource.openInApp')}</span>
                </ContextMenuItem>
                <ContextMenuSeparator />
                <ContextMenuItem onClick={handleCopy} className="gap-2">
                    <Copy className="size-4 shrink-0 text-muted-foreground" />
                    <span>{t('chat.endResource.copyLink')}</span>
                </ContextMenuItem>
            </ContextMenuContent>
        </ContextMenu>
    );
}

export const EndResourceCard = memo(function EndResourceCard({ resource, workspacePath = null }: EndResourceCardProps) {
    if (resource.type === 'website') {
        return <WebsiteResourceCard resource={resource as AssistantEndResource & { type: 'website' }} />;
    }
    if (!resource.path) return null;
    return <FileResourceCard resource={resource as AssistantEndResource & { type: 'file' }} workspacePath={workspacePath} />;
});
