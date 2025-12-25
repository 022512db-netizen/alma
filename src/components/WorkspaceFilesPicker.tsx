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
}

// Recursively flatten file tree, keeping only files (not directories)
function flattenFileTree(nodes: FileTreeNode[], parentPath = ''): FlatFile[] {
    const result: FlatFile[] = [];
    for (const node of nodes) {
        if (node.type === 'file') {
            result.push({
                name: node.name,
                path: node.path,
                parentPath,
            });
        } else if (node.type === 'directory' && node.children) {
            const newParentPath = parentPath ? `${parentPath}/${node.name}` : node.name;
            result.push(...flattenFileTree(node.children, newParentPath));
        }
    }
    return result;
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

    // Flatten and filter files based on search value
    const filteredFiles = useMemo((): FlatFile[] => {
        const allFiles = flattenFileTree(files);
        if (!searchValue) {
            return allFiles;
        }
        const search = searchValue.toLowerCase();
        return allFiles.filter(f => f.name.toLowerCase().includes(search) || f.path.toLowerCase().includes(search));
    }, [files, searchValue]);

    // Reset selection when filtered list changes or picker opens
    useEffect(() => {
        if (open) {
            setSelectedIndex(0);
        }
    }, [open, filteredFiles.length]);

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
        if (!open || filteredFiles.length === 0) return;

        const handleKeyDown = (e: KeyboardEvent) => {
            // Ctrl+N or ArrowDown: move down
            if (e.key === 'ArrowDown' || (e.ctrlKey && e.key === 'n')) {
                e.preventDefault();
                e.stopPropagation();
                setSelectedIndex(prev => (prev + 1) % filteredFiles.length);
                return;
            }
            // Ctrl+P or ArrowUp: move up
            if (e.key === 'ArrowUp' || (e.ctrlKey && e.key === 'p')) {
                e.preventDefault();
                e.stopPropagation();
                setSelectedIndex(prev => (prev - 1 + filteredFiles.length) % filteredFiles.length);
                return;
            }

            switch (e.key) {
                case 'Enter':
                    e.preventDefault();
                    e.stopPropagation();
                    if (filteredFiles[selectedIndex]) {
                        handleSelect(filteredFiles[selectedIndex]);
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
                        setSelectedIndex(prev => (prev - 1 + filteredFiles.length) % filteredFiles.length);
                    } else {
                        setSelectedIndex(prev => (prev + 1) % filteredFiles.length);
                    }
                    break;
            }
        };

        // Use capture phase to intercept events before textarea
        document.addEventListener('keydown', handleKeyDown, true);
        return () => document.removeEventListener('keydown', handleKeyDown, true);
    }, [open, onOpenChange, filteredFiles, selectedIndex, handleSelect]);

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
                        {filteredFiles.length === 0 ? (
                            <div className="py-4 text-center text-sm text-gray-500">{t('chat.noFilesFound')}</div>
                        ) : (
                            filteredFiles.map((file, index) => (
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
                            ))
                        )}
                    </div>
                </div>
            </PopoverContent>
        </Popover>
    );
}
