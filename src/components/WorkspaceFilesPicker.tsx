import { useMemo, useEffect, useState, useCallback, useRef } from 'react';
import { Popover, PopoverContent, PopoverAnchor } from '@/components/ui/popover';
import { useI18n } from '@/hooks';
import { File } from 'lucide-react';
import { cn } from '@/lib/utils';
import type { FileTreeNode } from '@/services/workspaceApiClient';

interface FlatFile {
    name: string;
    path: string;
    parentPath: string;
    modifiedAt?: string;
}

// Maximum number of files to display at once
const MAX_DISPLAY_FILES = 50;

// Recursively flatten file tree and collect all files
function flattenFileTree(nodes: FileTreeNode[], search: string, parentPath = ''): FlatFile[] {
    const result: FlatFile[] = [];
    const searchLower = search.toLowerCase();

    const traverse = (nodes: FileTreeNode[], parentPath: string): void => {
        for (const node of nodes) {
            if (node.type === 'file') {
                // Filter by search if provided
                if (!search || node.name.toLowerCase().includes(searchLower) || node.path.toLowerCase().includes(searchLower)) {
                    result.push({
                        name: node.name,
                        path: node.path,
                        parentPath,
                        modifiedAt: node.modifiedAt,
                    });
                }
            } else if (node.type === 'directory' && node.children) {
                const newParentPath = parentPath ? `${parentPath}/${node.name}` : node.name;
                traverse(node.children, newParentPath);
            }
        }
    };

    traverse(nodes, parentPath);
    return result;
}

// Sort files by modification time (most recent first), then take limit
function getSortedFiles(files: FlatFile[], limit: number): { files: FlatFile[]; hasMore: boolean } {
    // Sort by modifiedAt descending (most recent first)
    const sorted = [...files].sort((a, b) => {
        if (!a.modifiedAt && !b.modifiedAt) return 0;
        if (!a.modifiedAt) return 1;
        if (!b.modifiedAt) return -1;
        return new Date(b.modifiedAt).getTime() - new Date(a.modifiedAt).getTime();
    });

    return {
        files: sorted.slice(0, limit),
        hasMore: sorted.length > limit,
    };
}

export interface WorkspaceFilesPickerProps {
    open: boolean;
    onOpenChange: (open: boolean) => void;
    onSelect: (filePath: string) => void;
    searchValue: string;
    files: FileTreeNode[];
}

export function WorkspaceFilesPicker({ open, onOpenChange, onSelect, searchValue, files }: WorkspaceFilesPickerProps) {
    const { t } = useI18n();
    const [selectedIndex, setSelectedIndex] = useState(0);
    const listRef = useRef<HTMLDivElement>(null);

    // Lazily flatten, filter, and sort files only when picker is open
    // Sort by modification time (most recent first) and limit results
    const { displayFiles, hasMore } = useMemo(() => {
        if (!open) {
            return { displayFiles: [], hasMore: false };
        }
        const allFiles = flattenFileTree(files, searchValue);
        const { files: sortedFiles, hasMore } = getSortedFiles(allFiles, MAX_DISPLAY_FILES);
        return { displayFiles: sortedFiles, hasMore };
    }, [open, files, searchValue]);

    // Reset selection when filtered list changes or picker opens
    useEffect(() => {
        if (open) {
            setSelectedIndex(0);
        }
    }, [open, displayFiles.length]);

    // Scroll selected item into view
    useEffect(() => {
        if (!open || !listRef.current) return;
        const selectedItem = listRef.current.querySelector(`[data-index="${selectedIndex}"]`);
        if (selectedItem) {
            selectedItem.scrollIntoView({ block: 'nearest' });
        }
    }, [open, selectedIndex]);

    const handleSelect = useCallback(
        (file: FlatFile) => {
            onSelect(file.path);
            onOpenChange(false);
        },
        [onSelect, onOpenChange]
    );

    // Handle keyboard navigation
    useEffect(() => {
        if (!open || displayFiles.length === 0) return;

        const handleKeyDown = (e: KeyboardEvent) => {
            // Ctrl+N or ArrowDown: move down
            if (e.key === 'ArrowDown' || (e.ctrlKey && e.key === 'n')) {
                e.preventDefault();
                e.stopPropagation();
                setSelectedIndex(prev => (prev + 1) % displayFiles.length);
                return;
            }
            // Ctrl+P or ArrowUp: move up
            if (e.key === 'ArrowUp' || (e.ctrlKey && e.key === 'p')) {
                e.preventDefault();
                e.stopPropagation();
                setSelectedIndex(prev => (prev - 1 + displayFiles.length) % displayFiles.length);
                return;
            }

            switch (e.key) {
                case 'Enter':
                    e.preventDefault();
                    e.stopPropagation();
                    if (displayFiles[selectedIndex]) {
                        handleSelect(displayFiles[selectedIndex]);
                    }
                    break;
                case 'Escape':
                    e.preventDefault();
                    e.stopPropagation();
                    onOpenChange(false);
                    break;
                case 'Tab':
                    e.preventDefault();
                    e.stopPropagation();
                    if (e.shiftKey) {
                        setSelectedIndex(prev => (prev - 1 + displayFiles.length) % displayFiles.length);
                    } else {
                        setSelectedIndex(prev => (prev + 1) % displayFiles.length);
                    }
                    break;
            }
        };

        // Use capture phase to intercept events before textarea
        document.addEventListener('keydown', handleKeyDown, true);
        return () => document.removeEventListener('keydown', handleKeyDown, true);
    }, [open, onOpenChange, displayFiles, selectedIndex, handleSelect]);

    // Don't render if there are no files
    if (files.length === 0) {
        return null;
    }

    return (
        <Popover open={open} onOpenChange={onOpenChange}>
            <PopoverAnchor asChild>
                <span className="absolute bottom-full left-0" />
            </PopoverAnchor>
            <PopoverContent
                className="w-[360px] p-0"
                side="top"
                align="start"
                sideOffset={8}
                onOpenAutoFocus={e => e.preventDefault()}
                onCloseAutoFocus={e => e.preventDefault()}
            >
                <div className="overflow-hidden rounded-md border bg-popover text-popover-foreground">
                    <div className="px-2 py-1.5 text-xs font-medium text-muted-foreground">{t('chat.workspaceFiles')}</div>
                    <div ref={listRef} className="max-h-[280px] overflow-y-auto p-1">
                        {displayFiles.length === 0 ? (
                            <div className="py-4 text-center text-sm text-gray-500">{t('chat.noFilesFound')}</div>
                        ) : (
                            <>
                                {displayFiles.map((file, index) => (
                                    <div
                                        key={file.path}
                                        data-index={index}
                                        onClick={() => handleSelect(file)}
                                        onMouseEnter={() => setSelectedIndex(index)}
                                        className={cn(
                                            'flex cursor-pointer select-none items-center gap-2 rounded-sm px-2 py-1.5 text-sm outline-none transition-colors',
                                            index === selectedIndex
                                                ? 'bg-primary/15 text-foreground dark:bg-primary/25'
                                                : 'hover:bg-accent hover:text-accent-foreground'
                                        )}
                                    >
                                        <File size={14} className="text-muted-foreground flex-shrink-0" />
                                        <div className="flex-1 min-w-0">
                                            <div className="flex items-center gap-1">
                                                <span className="font-medium truncate">{file.name}</span>
                                            </div>
                                            {file.parentPath && <p className="text-xs text-muted-foreground truncate">{file.parentPath}</p>}
                                        </div>
                                    </div>
                                ))}
                                {hasMore && <div className="py-2 text-center text-xs text-muted-foreground">{t('chat.typeToFilter')}</div>}
                            </>
                        )}
                    </div>
                </div>
            </PopoverContent>
        </Popover>
    );
}
