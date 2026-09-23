import { memo, useState, useCallback, useMemo, useEffect, useRef, useDeferredValue, type ReactNode } from 'react';
import i18n from '@/lib/i18n';
import {
    AtSign,
    ChevronRight,
    ChevronDown,
    Folder,
    FolderOpen,
    RefreshCw,
    Loader2,
    Copy,
    Scissors,
    ClipboardPaste,
    Pencil,
    FolderOpen as RevealIcon,
    Trash2,
    FileText,
    Link,
    FolderPlus,
    Eye,
    EyeOff,
    PanelLeftClose,
    Search,
    X,
    FolderTree,
    ListCollapse,
    Paperclip,
} from 'lucide-react';
import { usePlatformContext } from '@/contexts/usePlatformContext';
import { useTranslation } from 'react-i18next';
import { cn } from '@/lib/utils';
import { useSetAtom } from 'jotai';
import { makeReferenceInsert, pendingReferenceInsertAtom } from '@/atoms/references';
import { formatFileUri } from '@/lib/references/core';
import { useAddScratchReference } from '@/components/references/scratchReferences';
import { useArtifactWorkspaceContext } from '@/contexts/useArtifactWorkspaceContext';
import type { FileTreeNode, StreamingFile } from '@/contexts/artifactWorkspaceContextDef';
import { Button } from '@/components/ui/button';
import { OverflowContainer } from '@/components/ui/overflow-container';
import { FileTypeIcon } from './FileTypeIcon';
import { ContextMenu, ContextMenuContent, ContextMenuItem, ContextMenuSeparator, ContextMenuTrigger } from '@/components/ui/context-menu';
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog';
import { Input } from '@/components/ui/input';
import { workspaceApiClient } from '@/services/workspaceApiClient';
import { collectDirectoryPaths, FILE_FILTER_RESULT_LIMIT, filterFileTree, parseFileFilterTokens } from './fileTreeFilter';

// Clipboard state for copy/cut/paste operations
interface ClipboardState {
    path: string;
    name: string;
    type: 'file' | 'directory';
    operation: 'copy' | 'cut';
}

interface FileTreeItemProps {
    node: FileTreeNode;
    level: number;
    selectedPath: string | null;
    onSelect: (path: string) => void;
    isStreaming?: boolean;
    expandedPaths: Set<string>;
    onToggleExpand: (path: string) => void;
    workspaceId: string | null;
    workspacePath: string | null;
    clipboard: ClipboardState | null;
    setClipboard: (state: ClipboardState | null) => void;
    onRefresh: () => void;
    platform: string;
    /** Lower-cased filter tokens to highlight inside the name (filter mode only). */
    highlight?: string[];
}

const FileTreeItem = memo(function FileTreeItem({
    node,
    level,
    selectedPath,
    onSelect,
    isStreaming,
    expandedPaths,
    onToggleExpand,
    workspaceId,
    workspacePath,
    clipboard,
    setClipboard,
    onRefresh,
    platform,
    highlight,
}: FileTreeItemProps) {
    const { t } = useTranslation();
    const isDirectory = node.type === 'directory';
    const isSelected = selectedPath === node.path;
    // The open file's row brings itself into view when it appears: a file
    // opened from a link or card is revealed by expanding its folders, whose
    // children load asynchronously, and the explorer remounts when reopened.
    const rowRef = useRef<HTMLDivElement>(null);
    useEffect(() => {
        if (isSelected) rowRef.current?.scrollIntoView({ block: 'nearest' });
    }, [isSelected]);
    const isExpanded = expandedPaths.has(node.path);

    // Rename dialog state
    const [isRenameDialogOpen, setIsRenameDialogOpen] = useState(false);
    const [newName, setNewName] = useState(node.name);
    const [isRenaming, setIsRenaming] = useState(false);
    const renameInputRef = useRef<HTMLInputElement>(null);

    // Delete confirm dialog state
    const [isDeleteDialogOpen, setIsDeleteDialogOpen] = useState(false);
    const [isDeleting, setIsDeleting] = useState(false);

    // New folder dialog state
    const [isNewFolderDialogOpen, setIsNewFolderDialogOpen] = useState(false);
    const [newFolderName, setNewFolderName] = useState('');
    const [isCreatingFolder, setIsCreatingFolder] = useState(false);
    const newFolderInputRef = useRef<HTMLInputElement>(null);

    const handleClick = useCallback(() => {
        if (isDirectory) {
            onToggleExpand(node.path);
        } else {
            onSelect(node.path);
        }
    }, [isDirectory, onSelect, onToggleExpand, node.path]);

    // Get file icon based on extension
    const getFileIcon = () => {
        if (isDirectory) {
            return isExpanded ? <FolderOpen className="size-4 shrink-0 text-muted-foreground" /> : <Folder className="size-4 shrink-0 text-muted-foreground" />;
        }
        if (isStreaming) {
            return <Loader2 className="size-4 shrink-0 text-primary animate-spin" />;
        }
        return <FileTypeIcon filename={node.name} />;
    };

    // "Reference in chat": insert an @token for this file/folder into the composer
    const setPendingReferenceInsert = useSetAtom(pendingReferenceInsertAtom);
    const handleReferenceInChat = useCallback(() => {
        if (!workspaceId) return;
        setPendingReferenceInsert(
            makeReferenceInsert({ label: node.name + (node.type === 'directory' ? '/' : ''), uri: formatFileUri(workspaceId, node.path), kind: 'file' })
        );
    }, [workspaceId, node, setPendingReferenceInsert]);

    // 「加入参考」: the file goes on the table for the discussion at hand
    // (30 min), to be picked into a question later from the 参考 page.
    const addScratch = useAddScratchReference();
    const handleAddScratch = useCallback(() => {
        if (!workspaceId) return;
        void addScratch({ kind: 'file', label: node.name, payload: { fileUri: formatFileUri(workspaceId, node.path) }, workspaceId });
    }, [workspaceId, node, addScratch]);

    // Handle copy
    const handleCopy = useCallback(() => {
        setClipboard({
            path: node.path,
            name: node.name,
            type: node.type,
            operation: 'copy',
        });
    }, [node, setClipboard]);

    // Handle cut
    const handleCut = useCallback(() => {
        setClipboard({
            path: node.path,
            name: node.name,
            type: node.type,
            operation: 'cut',
        });
    }, [node, setClipboard]);

    // Handle paste
    const handlePaste = useCallback(async () => {
        if (!clipboard || !workspaceId || !isDirectory) return;

        try {
            const targetDir = node.path;
            const sourceName = clipboard.name;
            const destinationPath = targetDir ? `${targetDir}/${sourceName}` : sourceName;

            // Check if destination already exists and generate unique name if needed
            // For simplicity, we'll just try the paste operation

            if (clipboard.operation === 'copy') {
                await workspaceApiClient.copyFile(workspaceId, clipboard.path, destinationPath);
            } else {
                await workspaceApiClient.moveFile(workspaceId, clipboard.path, destinationPath);
                setClipboard(null); // Clear clipboard after cut operation
            }

            onRefresh();
        } catch (error) {
            console.error('Paste failed:', error);
        }
    }, [clipboard, workspaceId, isDirectory, node.path, setClipboard, onRefresh]);

    // Handle rename
    const handleRename = useCallback(async () => {
        if (!workspaceId || !newName.trim() || newName === node.name) {
            setIsRenameDialogOpen(false);
            return;
        }

        setIsRenaming(true);
        try {
            await workspaceApiClient.renameFile(workspaceId, node.path, newName.trim());
            onRefresh();
            setIsRenameDialogOpen(false);
        } catch (error) {
            console.error('Rename failed:', error);
        } finally {
            setIsRenaming(false);
        }
    }, [workspaceId, node.path, node.name, newName, onRefresh]);

    // Handle delete
    const handleDelete = useCallback(async () => {
        if (!workspaceId) return;

        setIsDeleting(true);
        try {
            await workspaceApiClient.deleteFile(workspaceId, node.path);
            onRefresh();
            setIsDeleteDialogOpen(false);
        } catch (error) {
            console.error('Delete failed:', error);
        } finally {
            setIsDeleting(false);
        }
    }, [workspaceId, node.path, onRefresh]);

    // Handle reveal in finder/explorer
    const handleReveal = useCallback(() => {
        if (!workspacePath) return;
        const fullPath = `${workspacePath}/${node.path}`;
        window.systemFile?.showItemInFolder(fullPath);
    }, [workspacePath, node.path]);

    // Handle copy relative path
    const handleCopyRelativePath = useCallback(() => {
        navigator.clipboard.writeText(node.path);
    }, [node.path]);

    // Handle copy absolute path
    const handleCopyAbsolutePath = useCallback(() => {
        if (!workspacePath) return;
        const fullPath = `${workspacePath}/${node.path}`;
        navigator.clipboard.writeText(fullPath);
    }, [workspacePath, node.path]);

    // Open rename dialog
    const openRenameDialog = useCallback(() => {
        setNewName(node.name);
        setIsRenameDialogOpen(true);
        // Focus input after dialog opens
        setTimeout(() => {
            renameInputRef.current?.focus();
            renameInputRef.current?.select();
        }, 100);
    }, [node.name]);

    // Open new folder dialog
    const openNewFolderDialog = useCallback(() => {
        setNewFolderName('');
        setIsNewFolderDialogOpen(true);
        setTimeout(() => {
            newFolderInputRef.current?.focus();
        }, 100);
    }, []);

    // Handle create new folder
    const handleCreateFolder = useCallback(async () => {
        if (!workspaceId || !newFolderName.trim()) {
            setIsNewFolderDialogOpen(false);
            return;
        }

        setIsCreatingFolder(true);
        try {
            const newPath = node.path ? `${node.path}/${newFolderName.trim()}` : newFolderName.trim();
            await workspaceApiClient.createDirectory(workspaceId, newPath);
            onRefresh();
            setIsNewFolderDialogOpen(false);
            // Expand the current directory to show the new folder
            if (!expandedPaths.has(node.path)) {
                onToggleExpand(node.path);
            }
        } catch (error) {
            console.error('Create folder failed:', error);
        } finally {
            setIsCreatingFolder(false);
        }
    }, [workspaceId, node.path, newFolderName, onRefresh, expandedPaths, onToggleExpand]);

    const revealLabel = platform === 'darwin' ? t('fileExplorer.contextMenu.revealInFinder') : t('fileExplorer.contextMenu.revealInExplorer');

    return (
        <>
            <ContextMenu>
                <ContextMenuTrigger asChild>
                    <div
                        className={cn(
                            'flex items-center gap-1 py-1 px-2 cursor-pointer',
                            'hover:bg-muted/60',
                            isSelected && 'bg-primary/15 text-primary',
                            isStreaming && 'text-primary',
                            clipboard?.operation === 'cut' && clipboard?.path === node.path && 'opacity-50'
                        )}
                        style={{ paddingLeft: `${level * 12 + 8}px` }}
                        ref={rowRef}
                        data-tree-path={node.path}
                        onClick={handleClick}
                    >
                        {isDirectory && (
                            <span className="w-4 h-4 shrink-0 flex items-center justify-center">
                                {isExpanded ? (
                                    <ChevronDown className="size-3 shrink-0 text-muted-foreground" />
                                ) : (
                                    <ChevronRight className="size-3 shrink-0 text-muted-foreground" />
                                )}
                            </span>
                        )}
                        {!isDirectory && <span className="w-4 shrink-0" />}
                        {getFileIcon()}
                        <span className="text-sm truncate min-w-0 flex-1" title={node.name}>
                            {highlight && highlight.length > 0 ? renderHighlightedName(node.name, highlight) : node.name}
                        </span>
                        {isStreaming && <span className="text-[10px] shrink-0 text-primary/70 ml-1">{i18n.t('artifactsUi.writing')}</span>}
                    </div>
                </ContextMenuTrigger>
                <ContextMenuContent>
                    <ContextMenuItem onClick={handleReferenceInChat}>
                        <AtSign className="size-4 mr-2" />
                        {t('references.actions.referenceFile')}
                    </ContextMenuItem>
                    <ContextMenuItem onClick={handleAddScratch}>
                        <Paperclip className="size-4 mr-2" />
                        {t('references.scratch.add')}
                    </ContextMenuItem>
                    <ContextMenuSeparator />
                    <ContextMenuItem onClick={handleCopy}>
                        <Copy className="size-4 mr-2" />
                        {t('fileExplorer.contextMenu.copy')}
                    </ContextMenuItem>
                    <ContextMenuItem onClick={handleCut}>
                        <Scissors className="size-4 mr-2" />
                        {t('fileExplorer.contextMenu.cut')}
                    </ContextMenuItem>
                    {isDirectory && clipboard && (
                        <ContextMenuItem onClick={handlePaste}>
                            <ClipboardPaste className="size-4 mr-2" />
                            {t('fileExplorer.contextMenu.paste')}
                        </ContextMenuItem>
                    )}
                    {isDirectory && (
                        <ContextMenuItem onClick={openNewFolderDialog}>
                            <FolderPlus className="size-4 mr-2" />
                            {t('fileExplorer.contextMenu.newFolder')}
                        </ContextMenuItem>
                    )}
                    <ContextMenuSeparator />
                    <ContextMenuItem onClick={openRenameDialog}>
                        <Pencil className="size-4 mr-2" />
                        {t('fileExplorer.contextMenu.rename')}
                    </ContextMenuItem>
                    <ContextMenuItem onClick={handleReveal}>
                        <RevealIcon className="size-4 mr-2" />
                        {revealLabel}
                    </ContextMenuItem>
                    <ContextMenuSeparator />
                    <ContextMenuItem onClick={handleCopyRelativePath}>
                        <FileText className="size-4 mr-2" />
                        {t('fileExplorer.contextMenu.copyRelativePath')}
                    </ContextMenuItem>
                    <ContextMenuItem onClick={handleCopyAbsolutePath}>
                        <Link className="size-4 mr-2" />
                        {t('fileExplorer.contextMenu.copyAbsolutePath')}
                    </ContextMenuItem>
                    <ContextMenuSeparator />
                    <ContextMenuItem onClick={() => setIsDeleteDialogOpen(true)} className="text-destructive focus:text-destructive">
                        <Trash2 className="size-4 mr-2" />
                        {t('fileExplorer.contextMenu.delete')}
                    </ContextMenuItem>
                </ContextMenuContent>
            </ContextMenu>

            {isDirectory && isExpanded && node.children && (
                <div>
                    {node.children.map(child => (
                        <FileTreeItem
                            key={child.path}
                            node={child}
                            level={level + 1}
                            selectedPath={selectedPath}
                            onSelect={onSelect}
                            expandedPaths={expandedPaths}
                            onToggleExpand={onToggleExpand}
                            workspaceId={workspaceId}
                            workspacePath={workspacePath}
                            clipboard={clipboard}
                            setClipboard={setClipboard}
                            onRefresh={onRefresh}
                            platform={platform}
                            highlight={highlight}
                        />
                    ))}
                </div>
            )}

            {/* Rename Dialog */}
            <Dialog open={isRenameDialogOpen} onOpenChange={setIsRenameDialogOpen}>
                <DialogContent className="sm:max-w-[425px]">
                    <DialogHeader>
                        <DialogTitle>{t('fileExplorer.renameDialog.title')}</DialogTitle>
                    </DialogHeader>
                    <div className="px-5 pb-2">
                        <Input
                            ref={renameInputRef}
                            value={newName}
                            onChange={e => setNewName(e.target.value)}
                            placeholder={t('fileExplorer.renameDialog.placeholder')}
                            onKeyDown={e => {
                                if (e.key === 'Enter') {
                                    handleRename();
                                }
                            }}
                        />
                    </div>
                    <DialogFooter>
                        <Button variant="outline" onClick={() => setIsRenameDialogOpen(false)}>
                            {t('fileExplorer.renameDialog.cancel')}
                        </Button>
                        <Button onClick={handleRename} disabled={isRenaming || !newName.trim() || newName === node.name}>
                            {t('fileExplorer.renameDialog.save')}
                        </Button>
                    </DialogFooter>
                </DialogContent>
            </Dialog>

            {/* Delete Confirm Dialog */}
            <Dialog open={isDeleteDialogOpen} onOpenChange={setIsDeleteDialogOpen}>
                <DialogContent className="sm:max-w-[425px]">
                    <DialogHeader>
                        <DialogTitle>{t('fileExplorer.contextMenu.delete')}</DialogTitle>
                        <DialogDescription>{t('fileExplorer.contextMenu.deleteConfirm', { name: node.name })}</DialogDescription>
                    </DialogHeader>
                    <DialogFooter>
                        <Button variant="outline" onClick={() => setIsDeleteDialogOpen(false)}>
                            {t('fileExplorer.renameDialog.cancel')}
                        </Button>
                        <Button variant="destructive" onClick={handleDelete} disabled={isDeleting}>
                            {t('fileExplorer.contextMenu.delete')}
                        </Button>
                    </DialogFooter>
                </DialogContent>
            </Dialog>

            {/* New Folder Dialog */}
            <Dialog open={isNewFolderDialogOpen} onOpenChange={setIsNewFolderDialogOpen}>
                <DialogContent className="sm:max-w-[425px]">
                    <DialogHeader>
                        <DialogTitle>{t('fileExplorer.newFolderDialog.title')}</DialogTitle>
                    </DialogHeader>
                    <div className="px-5 pb-2">
                        <Input
                            ref={newFolderInputRef}
                            value={newFolderName}
                            onChange={e => setNewFolderName(e.target.value)}
                            placeholder={t('fileExplorer.newFolderDialog.placeholder')}
                            onKeyDown={e => {
                                if (e.key === 'Enter') {
                                    handleCreateFolder();
                                }
                            }}
                        />
                    </div>
                    <DialogFooter>
                        <Button variant="outline" onClick={() => setIsNewFolderDialogOpen(false)}>
                            {t('fileExplorer.newFolderDialog.cancel')}
                        </Button>
                        <Button onClick={handleCreateFolder} disabled={isCreatingFolder || !newFolderName.trim()}>
                            {t('fileExplorer.newFolderDialog.create')}
                        </Button>
                    </DialogFooter>
                </DialogContent>
            </Dialog>
        </>
    );
});

/** Wrap the first occurrence of each token in the name (case-insensitive); tokens that only hit the path leave the name untouched. */
function renderHighlightedName(name: string, tokens: string[]) {
    const lower = name.toLowerCase();
    const ranges: Array<[number, number]> = [];
    for (const tok of tokens) {
        const idx = lower.indexOf(tok);
        if (idx >= 0) ranges.push([idx, idx + tok.length]);
    }
    if (ranges.length === 0) return name;
    ranges.sort((a, b) => a[0] - b[0]);
    const parts: ReactNode[] = [];
    let cursor = 0;
    for (const [start, end] of ranges) {
        if (start < cursor) continue; // overlapping token, already covered
        if (start > cursor) parts.push(name.slice(cursor, start));
        parts.push(
            <span key={start} className="rounded-[2px] bg-primary/20 text-foreground">
                {name.slice(start, end)}
            </span>
        );
        cursor = end;
    }
    if (cursor < name.length) parts.push(name.slice(cursor));
    return parts;
}

// Helper to insert a file node at the correct position in the tree based on path
function insertNodeAtPath(tree: FileTreeNode[], pathParts: string[], fullPath: string, isFile: boolean): FileTreeNode[] {
    if (pathParts.length === 0) return tree;

    const [current, ...rest] = pathParts;
    const existingIndex = tree.findIndex(n => n.name === current);

    if (existingIndex >= 0) {
        // Node exists, recurse into it if it's a directory
        if (rest.length > 0 && tree[existingIndex].type === 'directory') {
            const updatedChildren = insertNodeAtPath(tree[existingIndex].children || [], rest, fullPath, isFile);
            const updatedTree = [...tree];
            updatedTree[existingIndex] = { ...tree[existingIndex], children: updatedChildren };
            return updatedTree;
        }
        return tree;
    }

    // Node doesn't exist, create it
    if (rest.length === 0) {
        // This is the file itself
        const newNode: FileTreeNode = {
            name: current,
            path: fullPath,
            type: isFile ? 'file' : 'directory',
        };
        return [...tree, newNode];
    } else {
        // This is an intermediate directory
        const currentPath = fullPath.split('/').slice(0, -rest.length).join('/');
        const newDir: FileTreeNode = {
            name: current,
            path: currentPath,
            type: 'directory',
            children: insertNodeAtPath([], rest, fullPath, isFile),
        };
        return [...tree, newDir];
    }
}

// Helper to get all parent directory paths for a file path
function getParentPaths(filePath: string, workspacePath: string | null): string[] {
    let relativePath = filePath;
    if (workspacePath && filePath.startsWith(workspacePath)) {
        relativePath = filePath.slice(workspacePath.length).replace(/^\//, '');
    }

    const parts = relativePath.split('/');
    const parentPaths: string[] = [];

    // Build up parent paths (excluding the file itself)
    for (let i = 1; i < parts.length; i++) {
        parentPaths.push(parts.slice(0, i).join('/'));
    }

    return parentPaths;
}

// Helper to convert streaming files to file tree nodes and merge with existing tree
function mergeStreamingFilesWithTree(
    fileTree: FileTreeNode[],
    streamingFiles: StreamingFile[],
    workspacePath: string | null
): {
    mergedTree: FileTreeNode[];
    streamingPaths: Set<string>;
    foldersToExpand: Set<string>;
} {
    const streamingPaths = new Set<string>();
    const foldersToExpand = new Set<string>();

    if (streamingFiles.length === 0) {
        return { mergedTree: fileTree, streamingPaths, foldersToExpand };
    }

    // Create a map of existing paths for quick lookup
    const existingPaths = new Set<string>();
    const collectPaths = (nodes: FileTreeNode[]) => {
        for (const node of nodes) {
            existingPaths.add(node.path);
            if (node.children) {
                collectPaths(node.children);
            }
        }
    };
    collectPaths(fileTree);

    let mergedTree = [...fileTree];

    for (const sf of streamingFiles) {
        // Convert absolute path to relative path if workspace path is known
        let relativePath = sf.filePath;
        if (workspacePath && sf.filePath.startsWith(workspacePath)) {
            relativePath = sf.filePath.slice(workspacePath.length).replace(/^\//, '');
        }

        streamingPaths.add(sf.filePath);
        streamingPaths.add(relativePath);

        // Add parent folders to expand set
        const parentPaths = getParentPaths(sf.filePath, workspacePath);
        for (const parentPath of parentPaths) {
            foldersToExpand.add(parentPath);
        }

        // Check if this file already exists in the tree
        if (!existingPaths.has(sf.filePath) && !existingPaths.has(relativePath)) {
            // Insert the file at the correct position in the tree
            const pathParts = relativePath.split('/');
            mergedTree = insertNodeAtPath(mergedTree, pathParts, relativePath, true);
            existingPaths.add(relativePath);
        }
    }

    return {
        mergedTree,
        streamingPaths,
        foldersToExpand,
    };
}

export const FileExplorer = memo(function FileExplorer({ onCollapse }: { onCollapse?: () => void } = {}) {
    const {
        fileTree,
        isLoadingFiles,
        selectedFilePath,
        selectFile,
        refreshFileTree,
        streamingFiles,
        workspacePath,
        workspaceId,
        showHiddenFiles,
        setShowHiddenFiles,
        revealPathRequest,
    } = useArtifactWorkspaceContext();

    // Track manually expanded/collapsed paths
    const [expandedPaths, setExpandedPaths] = useState<Set<string>>(() => new Set());

    // Filter work follows a deferred query so typing stays responsive. Search
    // expands only the ancestor paths needed to reveal a match; explicit user
    // expansion/collapse is kept separately and reset for each query.
    const [isFilterOpen, setIsFilterOpen] = useState(false);
    const [filterQuery, setFilterQuery] = useState('');
    const deferredFilterQuery = useDeferredValue(filterQuery);
    const [filterExpanded, setFilterExpanded] = useState<Set<string>>(() => new Set());
    const [filterCollapsed, setFilterCollapsed] = useState<Set<string>>(() => new Set());
    const filterInputRef = useRef<HTMLInputElement>(null);
    const filterTokens = useMemo(() => parseFileFilterTokens(filterQuery.trim() ? deferredFilterQuery : ''), [deferredFilterQuery, filterQuery]);
    const isFiltering = filterTokens.length > 0;

    // Reveal request from outside (a directory resource card was clicked):
    // expand every ancestor of the target plus the target itself. Node paths
    // are workspace-relative with '/' separators, matching the request.
    useEffect(() => {
        if (!revealPathRequest) return;
        const parts = revealPathRequest.path.split('/').filter(Boolean);
        if (parts.length === 0) return;
        setExpandedPaths(prev => {
            const next = new Set(prev);
            let acc = '';
            for (const part of parts) {
                acc = acc ? `${acc}/${part}` : part;
                next.add(acc);
            }
            return next;
        });
        // Bring the target row into view once its folders have rendered (their
        // children can load asynchronously). A row already on screen does not
        // remount, so the selected-row effect alone would not scroll to it.
        const target = revealPathRequest.path;
        let tries = 0;
        const timer = window.setInterval(() => {
            const row = document.querySelector(`[data-tree-path="${CSS.escape(target)}"]`);
            if (row) row.scrollIntoView({ block: 'center' });
            if (row || ++tries >= 20) window.clearInterval(timer);
        }, 50);
        return () => window.clearInterval(timer);
    }, [revealPathRequest]);

    // Track if user has manually collapsed any folder during streaming (to stop all auto-expand)
    const [userCollapsedDuringStreaming, setUserCollapsedDuringStreaming] = useState(false);

    // Clipboard state for copy/cut/paste
    const [clipboard, setClipboard] = useState<ClipboardState | null>(null);

    // New folder dialog state for root level
    const [isRootNewFolderDialogOpen, setIsRootNewFolderDialogOpen] = useState(false);
    const [rootNewFolderName, setRootNewFolderName] = useState('');
    const [isCreatingRootFolder, setIsCreatingRootFolder] = useState(false);
    const rootNewFolderInputRef = useRef<HTMLInputElement>(null);

    // Platform detection
    const { platform } = usePlatformContext();
    const { t } = useTranslation();

    // Merge streaming files with file tree
    const { mergedTree, streamingPaths, foldersToExpand } = useMemo(
        () => mergeStreamingFilesWithTree(fileTree, streamingFiles, workspacePath),
        [fileTree, streamingFiles, workspacePath]
    );

    const filterResult = useMemo(() => (isFiltering ? filterFileTree(mergedTree, filterTokens) : null), [mergedTree, filterTokens, isFiltering]);
    const visibleTree = filterResult?.nodes ?? mergedTree;

    const effectiveExpandedPaths = useMemo(() => {
        if (!isFiltering) return expandedPaths;
        const next = new Set(filterResult?.autoExpandedPaths);
        for (const path of filterExpanded) next.add(path);
        for (const path of filterCollapsed) next.delete(path);
        return next;
    }, [isFiltering, expandedPaths, filterResult, filterExpanded, filterCollapsed]);

    const openFilter = useCallback(() => {
        setIsFilterOpen(true);
        setTimeout(() => filterInputRef.current?.focus(), 50);
    }, []);

    const closeFilter = useCallback(() => {
        setIsFilterOpen(false);
        setFilterQuery('');
        setFilterExpanded(new Set());
        setFilterCollapsed(new Set());
    }, []);

    const handleFilterChange = useCallback((value: string) => {
        setFilterQuery(value);
        setFilterExpanded(new Set());
        setFilterCollapsed(new Set());
    }, []);

    // Reset user-collapsed flag when streaming ends
    const isStreaming = streamingFiles.length > 0;
    const wasStreamingRef = useRef(false);
    useEffect(() => {
        if (wasStreamingRef.current && !isStreaming) {
            // Streaming just ended, reset flag
            setUserCollapsedDuringStreaming(false);
        }
        wasStreamingRef.current = isStreaming;
    }, [isStreaming]);

    // Auto-expand folders containing streaming files (only when AI is writing files)
    useEffect(() => {
        // Only auto-expand when there are streaming files and user hasn't collapsed any folder
        if (foldersToExpand.size === 0 || userCollapsedDuringStreaming) {
            return;
        }

        setExpandedPaths(prev => {
            const newSet = new Set(prev);

            for (const folder of foldersToExpand) {
                newSet.add(folder);
            }

            // Only update if something changed
            if (newSet.size !== prev.size || [...newSet].some(p => !prev.has(p))) {
                return newSet;
            }
            return prev;
        });
    }, [foldersToExpand, userCollapsedDuringStreaming]);

    // Toggle expand/collapse for a directory
    const handleToggleExpand = useCallback(
        (path: string) => {
            if (isFiltering) {
                const isExpanded = effectiveExpandedPaths.has(path);
                setFilterExpanded(prev => {
                    const next = new Set(prev);
                    if (isExpanded) next.delete(path);
                    else next.add(path);
                    return next;
                });
                setFilterCollapsed(prev => {
                    const next = new Set(prev);
                    if (isExpanded) next.add(path);
                    else next.delete(path);
                    return next;
                });
                return;
            }
            setExpandedPaths(prev => {
                const newSet = new Set(prev);
                if (newSet.has(path)) {
                    newSet.delete(path);
                    // Mark that user has collapsed during streaming to stop all auto-expand
                    if (isStreaming) {
                        setUserCollapsedDuringStreaming(true);
                    }
                } else {
                    newSet.add(path);
                }
                return newSet;
            });
        },
        [isStreaming, isFiltering, effectiveExpandedPaths]
    );

    const handleExpandAll = useCallback(() => {
        const allDirectories = collectDirectoryPaths(visibleTree);
        if (isFiltering) {
            setFilterExpanded(allDirectories);
            setFilterCollapsed(new Set());
            return;
        }
        setExpandedPaths(allDirectories);
    }, [isFiltering, visibleTree]);

    const handleCollapseAll = useCallback(() => {
        if (isFiltering) {
            setFilterExpanded(new Set());
            setFilterCollapsed(collectDirectoryPaths(visibleTree));
            return;
        }
        setExpandedPaths(new Set());
        if (isStreaming) setUserCollapsedDuringStreaming(true);
    }, [isFiltering, isStreaming, visibleTree]);

    // Check if a node is streaming
    const isNodeStreaming = useCallback(
        (node: FileTreeNode) => {
            return streamingPaths.has(node.path);
        },
        [streamingPaths]
    );

    // Refresh handler
    const handleRefresh = useCallback(() => {
        refreshFileTree();
    }, [refreshFileTree]);

    // Open root new folder dialog
    const openRootNewFolderDialog = useCallback(() => {
        setRootNewFolderName('');
        setIsRootNewFolderDialogOpen(true);
        setTimeout(() => {
            rootNewFolderInputRef.current?.focus();
        }, 100);
    }, []);

    // Handle create new folder at root level
    const handleCreateRootFolder = useCallback(async () => {
        if (!workspaceId || !rootNewFolderName.trim()) {
            setIsRootNewFolderDialogOpen(false);
            return;
        }

        setIsCreatingRootFolder(true);
        try {
            await workspaceApiClient.createDirectory(workspaceId, rootNewFolderName.trim());
            refreshFileTree();
            setIsRootNewFolderDialogOpen(false);
        } catch (error) {
            console.error('Create folder failed:', error);
        } finally {
            setIsCreatingRootFolder(false);
        }
    }, [workspaceId, rootNewFolderName, refreshFileTree]);

    // Toggle hidden files handler
    const handleToggleHiddenFiles = useCallback(() => {
        setShowHiddenFiles(!showHiddenFiles);
    }, [showHiddenFiles, setShowHiddenFiles]);

    return (
        <div className="h-full flex flex-col">
            <div className="flex h-8 shrink-0 items-center justify-between overflow-hidden border-b border-border px-2">
                <span className="min-w-0 flex-1 truncate whitespace-nowrap pr-1 text-xs font-medium uppercase text-muted-foreground">
                    {i18n.t('artifactsUi.explorer')}
                </span>
                <div className="flex shrink-0 items-center gap-0.5">
                    <Button
                        variant="ghost"
                        size="icon-xs"
                        className={cn(isFilterOpen && 'bg-muted text-foreground')}
                        onClick={isFilterOpen ? closeFilter : openFilter}
                        title={t('fileExplorer.filter', 'Filter files')}
                    >
                        <Search className="size-3" />
                    </Button>
                    <Button
                        variant="ghost"
                        size="icon-xs"
                        onClick={handleCollapseAll}
                        title={t('fileExplorer.collapseAll')}
                        aria-label={t('fileExplorer.collapseAll')}
                    >
                        <ListCollapse className="size-3" />
                    </Button>
                    <Button
                        variant="ghost"
                        size="icon-xs"
                        onClick={handleExpandAll}
                        title={t('fileExplorer.expandAll')}
                        aria-label={t('fileExplorer.expandAll')}
                    >
                        <FolderTree className="size-3" />
                    </Button>
                    <Button
                        variant="ghost"
                        size="icon-xs"
                        onClick={handleToggleHiddenFiles}
                        title={showHiddenFiles ? t('fileExplorer.hideHiddenFiles') : t('fileExplorer.showHiddenFiles')}
                    >
                        {showHiddenFiles ? <Eye className="size-3" /> : <EyeOff className="size-3" />}
                    </Button>
                    <Button variant="ghost" size="icon-xs" onClick={handleRefresh} disabled={isLoadingFiles}>
                        <RefreshCw className={cn('size-3', isLoadingFiles && 'animate-spin')} />
                    </Button>
                    {onCollapse && (
                        <Button variant="ghost" size="icon-xs" onClick={onCollapse} title={t('fileExplorer.collapse', 'Collapse explorer')}>
                            <PanelLeftClose className="size-3" />
                        </Button>
                    )}
                </div>
            </div>
            {isFilterOpen && (
                <div className="relative border-b border-border px-2 py-1">
                    <Search className="pointer-events-none absolute left-3.5 top-1/2 size-3 -translate-y-1/2 text-muted-foreground" />
                    <Input
                        ref={filterInputRef}
                        value={filterQuery}
                        onChange={e => handleFilterChange(e.target.value)}
                        placeholder={t('fileExplorer.filterPlaceholder', 'Filter by name or path…')}
                        className="h-6 rounded-md border-transparent bg-muted/60 pl-6 pr-6 text-xs shadow-none focus-visible:ring-1"
                        spellCheck={false}
                        autoComplete="off"
                        onKeyDown={e => {
                            if (e.key === 'Escape') {
                                e.preventDefault();
                                if (filterQuery) handleFilterChange('');
                                else closeFilter();
                            }
                        }}
                    />
                    {filterQuery && (
                        <button
                            type="button"
                            className="absolute right-3 top-1/2 -translate-y-1/2 text-muted-foreground hover:text-foreground"
                            onClick={() => handleFilterChange('')}
                            aria-label={t('fileExplorer.clearFilter', 'Clear filter')}
                        >
                            <X className="size-3" />
                        </button>
                    )}
                </div>
            )}
            <ContextMenu>
                <ContextMenuTrigger asChild>
                    <OverflowContainer className="flex-1 min-h-0">
                        <div className="py-1 min-h-full">
                            {mergedTree.length === 0 && !isLoadingFiles && streamingFiles.length === 0 && (
                                <div className="px-4 py-8 text-center text-sm text-muted-foreground">{i18n.t('artifactsUi.noFilesYet')}</div>
                            )}
                            {isFiltering && mergedTree.length > 0 && visibleTree.length === 0 && (
                                <div className="px-4 py-8 text-center text-sm text-muted-foreground">{t('fileExplorer.noMatches', 'No files match')}</div>
                            )}
                            {isFiltering && filterResult?.isLimited && (
                                <div className="px-3 py-1.5 text-xs text-muted-foreground" role="status">
                                    {t('fileExplorer.resultLimit', { count: FILE_FILTER_RESULT_LIMIT })}
                                </div>
                            )}
                            {visibleTree.map(node => (
                                <FileTreeItem
                                    key={node.path}
                                    node={node}
                                    level={0}
                                    selectedPath={selectedFilePath}
                                    onSelect={selectFile}
                                    isStreaming={isNodeStreaming(node)}
                                    expandedPaths={effectiveExpandedPaths}
                                    onToggleExpand={handleToggleExpand}
                                    workspaceId={workspaceId}
                                    workspacePath={workspacePath}
                                    clipboard={clipboard}
                                    setClipboard={setClipboard}
                                    onRefresh={handleRefresh}
                                    platform={platform}
                                    highlight={isFiltering ? filterTokens : undefined}
                                />
                            ))}
                        </div>
                    </OverflowContainer>
                </ContextMenuTrigger>
                <ContextMenuContent>
                    <ContextMenuItem onClick={openRootNewFolderDialog}>
                        <FolderPlus className="size-4 mr-2" />
                        {t('fileExplorer.contextMenu.newFolder')}
                    </ContextMenuItem>
                </ContextMenuContent>
            </ContextMenu>

            {/* Root New Folder Dialog */}
            <Dialog open={isRootNewFolderDialogOpen} onOpenChange={setIsRootNewFolderDialogOpen}>
                <DialogContent className="sm:max-w-[425px]">
                    <DialogHeader>
                        <DialogTitle>{t('fileExplorer.newFolderDialog.title')}</DialogTitle>
                    </DialogHeader>
                    <div className="px-5 pb-2">
                        <Input
                            ref={rootNewFolderInputRef}
                            value={rootNewFolderName}
                            onChange={e => setRootNewFolderName(e.target.value)}
                            placeholder={t('fileExplorer.newFolderDialog.placeholder')}
                            onKeyDown={e => {
                                if (e.key === 'Enter') {
                                    handleCreateRootFolder();
                                }
                            }}
                        />
                    </div>
                    <DialogFooter>
                        <Button variant="outline" onClick={() => setIsRootNewFolderDialogOpen(false)}>
                            {t('fileExplorer.newFolderDialog.cancel')}
                        </Button>
                        <Button onClick={handleCreateRootFolder} disabled={isCreatingRootFolder || !rootNewFolderName.trim()}>
                            {t('fileExplorer.newFolderDialog.create')}
                        </Button>
                    </DialogFooter>
                </DialogContent>
            </Dialog>
        </div>
    );
});
