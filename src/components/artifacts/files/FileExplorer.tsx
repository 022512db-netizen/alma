import { memo, useState, useCallback, useMemo } from 'react';
import { ChevronRight, ChevronDown, File, Folder, FolderOpen, RefreshCw, Loader2 } from 'lucide-react';
import { cn } from '@/lib/utils';
import { useArtifactWorkspaceContext } from '@/contexts/useArtifactWorkspaceContext';
import type { FileTreeNode, StreamingFile } from '@/contexts/artifactWorkspaceContextDef';
import { Button } from '@/components/ui/button';
import { ScrollArea } from '@/components/ui/scroll-area';

interface FileTreeItemProps {
    node: FileTreeNode;
    level: number;
    selectedPath: string | null;
    onSelect: (path: string) => void;
    isStreaming?: boolean;
}

const FileTreeItem = memo(function FileTreeItem({ node, level, selectedPath, onSelect, isStreaming }: FileTreeItemProps) {
    const [isExpanded, setIsExpanded] = useState(level === 0);
    const isDirectory = node.type === 'directory';
    const isSelected = selectedPath === node.path;

    const handleClick = useCallback(() => {
        if (isDirectory) {
            setIsExpanded(prev => !prev);
        } else {
            onSelect(node.path);
        }
    }, [isDirectory, onSelect, node.path]);

    // Get file icon based on extension
    const getFileIcon = () => {
        if (isDirectory) {
            return isExpanded ? <FolderOpen className="size-4 text-yellow-500" /> : <Folder className="size-4 text-yellow-500" />;
        }
        if (isStreaming) {
            return <Loader2 className="size-4 text-primary animate-spin" />;
        }
        return <File className="size-4 text-muted-foreground" />;
    };

    return (
        <>
            <div
                className={cn(
                    'flex items-center gap-1 py-1 px-2 cursor-pointer rounded-sm',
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
                <span className="text-sm truncate">{node.name}</span>
                {isStreaming && <span className="text-[10px] text-primary/70 ml-1">writing...</span>}
            </div>
            {isDirectory && isExpanded && node.children && (
                <div>
                    {node.children.map(child => (
                        <FileTreeItem key={child.path} node={child} level={level + 1} selectedPath={selectedPath} onSelect={onSelect} />
                    ))}
                </div>
            )}
        </>
    );
});

// Helper to convert streaming files to file tree nodes and merge with existing tree
function mergeStreamingFilesWithTree(
    fileTree: FileTreeNode[],
    streamingFiles: StreamingFile[],
    workspacePath: string | null
): {
    mergedTree: FileTreeNode[];
    streamingPaths: Set<string>;
} {
    const streamingPaths = new Set<string>();

    if (streamingFiles.length === 0) {
        return { mergedTree: fileTree, streamingPaths };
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

    // Find streaming files that don't exist in the tree yet
    const newStreamingNodes: FileTreeNode[] = [];

    for (const sf of streamingFiles) {
        // Convert absolute path to relative path if workspace path is known
        let relativePath = sf.filePath;
        if (workspacePath && sf.filePath.startsWith(workspacePath)) {
            relativePath = sf.filePath.slice(workspacePath.length).replace(/^\//, '');
        }

        streamingPaths.add(sf.filePath);
        streamingPaths.add(relativePath);

        // Check if this file already exists in the tree
        if (!existingPaths.has(sf.filePath) && !existingPaths.has(relativePath)) {
            // Create a new file node for the streaming file
            const fileName = sf.filePath.split('/').pop() || sf.filePath;
            newStreamingNodes.push({
                name: fileName,
                path: sf.filePath,
                type: 'file',
            });
        }
    }

    // If no new nodes, return original tree
    if (newStreamingNodes.length === 0) {
        return { mergedTree: fileTree, streamingPaths };
    }

    // Merge new nodes at the end of the root level (simplified approach)
    return {
        mergedTree: [...fileTree, ...newStreamingNodes],
        streamingPaths,
    };
}

export const FileExplorer = memo(function FileExplorer() {
    const { fileTree, isLoadingFiles, selectedFilePath, selectFile, refreshFileTree, streamingFiles, workspacePath } = useArtifactWorkspaceContext();

    // Merge streaming files with file tree
    const { mergedTree, streamingPaths } = useMemo(
        () => mergeStreamingFilesWithTree(fileTree, streamingFiles, workspacePath),
        [fileTree, streamingFiles, workspacePath]
    );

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
                <Button variant="ghost" size="sm" className="h-6 w-6 p-0" onClick={refreshFileTree} disabled={isLoadingFiles}>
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
                        />
                    ))}
                </div>
            </ScrollArea>
        </div>
    );
});
