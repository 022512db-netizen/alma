import { memo, useState, useCallback, useMemo, useEffect } from 'react';
import { ChevronRight, ChevronDown, Folder, FolderOpen, RefreshCw, Loader2 } from 'lucide-react';
import { cn } from '@/lib/utils';
import { useArtifactWorkspaceContext } from '@/contexts/useArtifactWorkspaceContext';
import type { FileTreeNode, StreamingFile } from '@/contexts/artifactWorkspaceContextDef';
import { Button } from '@/components/ui/button';
import { ScrollArea } from '@/components/ui/scroll-area';
import { FileTypeIcon } from './FileTypeIcon';

interface FileTreeItemProps {
    node: FileTreeNode;
    level: number;
    selectedPath: string | null;
    onSelect: (path: string) => void;
    isStreaming?: boolean;
    expandedPaths: Set<string>;
    onToggleExpand: (path: string) => void;
}

const FileTreeItem = memo(function FileTreeItem({ node, level, selectedPath, onSelect, isStreaming, expandedPaths, onToggleExpand }: FileTreeItemProps) {
    const isDirectory = node.type === 'directory';
    const isSelected = selectedPath === node.path;
    const isExpanded = expandedPaths.has(node.path);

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
            return isExpanded ? <FolderOpen className="size-4 text-muted-foreground" /> : <Folder className="size-4 text-muted-foreground" />;
        }
        if (isStreaming) {
            return <Loader2 className="size-4 text-primary animate-spin" />;
        }
        return <FileTypeIcon filename={node.name} />;
    };

    return (
        <>
            <div
                className={cn(
                    'flex items-center gap-1 py-1 px-2 cursor-pointer',
                    'hover:bg-muted/60',
                    isSelected && 'bg-primary/15 text-primary',
                    isStreaming && 'text-primary'
                )}
                style={{ paddingLeft: `${level * 12 + 8}px` }}
                onClick={handleClick}
            >
                {isDirectory && (
                    <span className="w-4 h-4 flex items-center justify-center">
                        {isExpanded ? <ChevronDown className="size-3 text-muted-foreground" /> : <ChevronRight className="size-3 text-muted-foreground" />}
                    </span>
                )}
                {!isDirectory && <span className="w-4" />}
                {getFileIcon()}
                <span className="text-sm truncate" title={node.name}>
                    {node.name}
                </span>
                {isStreaming && <span className="text-[10px] text-primary/70 ml-1">writing...</span>}
            </div>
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
                        />
                    ))}
                </div>
            )}
        </>
    );
});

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

// Helper to collect all directory paths from tree for initial expansion
function collectDirectoryPaths(nodes: FileTreeNode[], level: number, maxLevel: number): string[] {
    const paths: string[] = [];
    for (const node of nodes) {
        if (node.type === 'directory') {
            if (level < maxLevel) {
                paths.push(node.path);
            }
            if (node.children) {
                paths.push(...collectDirectoryPaths(node.children, level + 1, maxLevel));
            }
        }
    }
    return paths;
}

export const FileExplorer = memo(function FileExplorer() {
    const { fileTree, isLoadingFiles, selectedFilePath, selectFile, refreshFileTree, streamingFiles, workspacePath } = useArtifactWorkspaceContext();

    // Track manually expanded/collapsed paths
    const [expandedPaths, setExpandedPaths] = useState<Set<string>>(() => new Set());

    // Merge streaming files with file tree
    const { mergedTree, streamingPaths, foldersToExpand } = useMemo(
        () => mergeStreamingFilesWithTree(fileTree, streamingFiles, workspacePath),
        [fileTree, streamingFiles, workspacePath]
    );

    // Auto-expand root level directories and folders containing streaming files
    useEffect(() => {
        setExpandedPaths(prev => {
            const newSet = new Set(prev);

            // Auto-expand root level directories
            const rootDirs = collectDirectoryPaths(mergedTree, 0, 1);
            for (const dir of rootDirs) {
                newSet.add(dir);
            }

            // Auto-expand folders containing streaming files
            for (const folder of foldersToExpand) {
                newSet.add(folder);
            }

            // Only update if something changed
            if (newSet.size !== prev.size || [...newSet].some(p => !prev.has(p))) {
                return newSet;
            }
            return prev;
        });
    }, [mergedTree, foldersToExpand]);

    // Toggle expand/collapse for a directory
    const handleToggleExpand = useCallback((path: string) => {
        setExpandedPaths(prev => {
            const newSet = new Set(prev);
            if (newSet.has(path)) {
                newSet.delete(path);
            } else {
                newSet.add(path);
            }
            return newSet;
        });
    }, []);

    // Check if a node is streaming
    const isNodeStreaming = useCallback(
        (node: FileTreeNode) => {
            return streamingPaths.has(node.path);
        },
        [streamingPaths]
    );

    return (
        <div className="h-full flex flex-col">
            <div className="flex items-center justify-between p-2 border-b border-border">
                <span className="text-xs font-medium text-muted-foreground uppercase">Explorer</span>
                <Button variant="ghost" size="icon" className="size-6 rounded-md" onClick={() => refreshFileTree()} disabled={isLoadingFiles}>
                    <RefreshCw className={cn('size-3', isLoadingFiles && 'animate-spin')} />
                </Button>
            </div>
            <ScrollArea className="flex-1">
                <div className="py-1">
                    {mergedTree.length === 0 && !isLoadingFiles && streamingFiles.length === 0 && (
                        <div className="px-4 py-8 text-center text-sm text-muted-foreground">No files yet. AI will create files here.</div>
                    )}
                    {mergedTree.map(node => (
                        <FileTreeItem
                            key={node.path}
                            node={node}
                            level={0}
                            selectedPath={selectedFilePath}
                            onSelect={selectFile}
                            isStreaming={isNodeStreaming(node)}
                            expandedPaths={expandedPaths}
                            onToggleExpand={handleToggleExpand}
                        />
                    ))}
                </div>
            </ScrollArea>
        </div>
    );
});
