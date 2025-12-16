import { memo, useState, useCallback } from 'react';
import { ChevronRight, ChevronDown, File, Folder, FolderOpen, RefreshCw } from 'lucide-react';
import { cn } from '@/lib/utils';
import { useArtifactWorkspaceContext } from '@/contexts/useArtifactWorkspaceContext';
import type { FileTreeNode } from '@/contexts/artifactWorkspaceContextDef';
import { Button } from '@/components/ui/button';
import { ScrollArea } from '@/components/ui/scroll-area';

interface FileTreeItemProps {
    node: FileTreeNode;
    level: number;
    selectedPath: string | null;
    onSelect: (path: string) => void;
}

const FileTreeItem = memo(function FileTreeItem({ node, level, selectedPath, onSelect }: FileTreeItemProps) {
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
        return <File className="size-4 text-muted-foreground" />;
    };

    return (
        <>
            <div
                className={cn('flex items-center gap-1 py-1 px-2 cursor-pointer rounded-sm', 'hover:bg-muted/60', isSelected && 'bg-primary/15 text-primary')}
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

export const FileExplorer = memo(function FileExplorer() {
    const { fileTree, isLoadingFiles, selectedFilePath, selectFile, refreshFileTree } = useArtifactWorkspaceContext();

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
                    {fileTree.length === 0 && !isLoadingFiles && (
                        <div className="px-4 py-8 text-center text-sm text-muted-foreground">No files yet. AI will create files here.</div>
                    )}
                    {fileTree.map(node => (
                        <FileTreeItem key={node.path} node={node} level={0} selectedPath={selectedFilePath} onSelect={selectFile} />
                    ))}
                </div>
            </ScrollArea>
        </div>
    );
});
