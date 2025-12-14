import { useMemo, useEffect, useState, useCallback, useRef } from 'react';
import { Popover, PopoverContent, PopoverAnchor } from '@/components/ui/popover';
import { usePrompts, useI18n } from '@/hooks';
import { Sparkles } from 'lucide-react';
import { cn } from '@/lib/utils';
import type { Prompt } from '@/types/prompt';

export interface PromptsPickerProps {
    open: boolean;
    onOpenChange: (open: boolean) => void;
    onSelect: (prompt: Prompt) => void;
    searchValue: string;
}

export function PromptsPicker({ open, onOpenChange, onSelect, searchValue }: PromptsPickerProps) {
    const { t } = useI18n();
    const { prompts } = usePrompts();
    const [selectedIndex, setSelectedIndex] = useState(0);
    const listRef = useRef<HTMLDivElement>(null);

    // Filter prompts based on search value (text after /)
    const filteredPrompts = useMemo(() => {
        if (!searchValue) return prompts;
        const search = searchValue.toLowerCase();
        return prompts.filter(p => p.name.toLowerCase().includes(search) || p.content.toLowerCase().includes(search));
    }, [prompts, searchValue]);

    // Reset selection when filtered list changes or picker opens
    useEffect(() => {
        if (open) {
            setSelectedIndex(0);
        }
    }, [open, filteredPrompts.length]);

    // Scroll selected item into view
    useEffect(() => {
        if (!open || !listRef.current) return;
        const selectedItem = listRef.current.querySelector(`[data-index="${selectedIndex}"]`);
        if (selectedItem) {
            selectedItem.scrollIntoView({ block: 'nearest' });
        }
    }, [open, selectedIndex]);

    const handleSelect = useCallback(
        (prompt: Prompt) => {
            onSelect(prompt);
            onOpenChange(false);
        },
        [onSelect, onOpenChange]
    );

    // Handle keyboard navigation
    useEffect(() => {
        if (!open || filteredPrompts.length === 0) return;

        const handleKeyDown = (e: KeyboardEvent) => {
            // Ctrl+N or ArrowDown: move down
            if (e.key === 'ArrowDown' || (e.ctrlKey && e.key === 'n')) {
                e.preventDefault();
                e.stopPropagation();
                setSelectedIndex(prev => (prev + 1) % filteredPrompts.length);
                return;
            }
            // Ctrl+P or ArrowUp: move up
            if (e.key === 'ArrowUp' || (e.ctrlKey && e.key === 'p')) {
                e.preventDefault();
                e.stopPropagation();
                setSelectedIndex(prev => (prev - 1 + filteredPrompts.length) % filteredPrompts.length);
                return;
            }

            switch (e.key) {
                case 'Enter':
                    e.preventDefault();
                    e.stopPropagation();
                    if (filteredPrompts[selectedIndex]) {
                        handleSelect(filteredPrompts[selectedIndex]);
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
                        setSelectedIndex(prev => (prev - 1 + filteredPrompts.length) % filteredPrompts.length);
                    } else {
                        setSelectedIndex(prev => (prev + 1) % filteredPrompts.length);
                    }
                    break;
            }
        };

        // Use capture phase to intercept events before textarea
        document.addEventListener('keydown', handleKeyDown, true);
        return () => document.removeEventListener('keydown', handleKeyDown, true);
    }, [open, onOpenChange, filteredPrompts, selectedIndex, handleSelect]);

    if (prompts.length === 0) {
        return null;
    }

    return (
        <Popover open={open} onOpenChange={onOpenChange}>
            <PopoverAnchor asChild>
                <span className="absolute bottom-full left-0" />
            </PopoverAnchor>
            <PopoverContent
                className="w-[280px] p-0"
                side="top"
                align="start"
                sideOffset={8}
                onOpenAutoFocus={e => e.preventDefault()}
                onCloseAutoFocus={e => e.preventDefault()}
            >
                <div className="overflow-hidden rounded-md border bg-popover text-popover-foreground">
                    <div className="px-2 py-1.5 text-xs font-medium text-muted-foreground">{t('settings.prompts.title')}</div>
                    <div ref={listRef} className="max-h-[200px] overflow-y-auto p-1">
                        {filteredPrompts.length === 0 ? (
                            <div className="py-4 text-center text-sm text-gray-500">{t('settings.prompts.noPrompts')}</div>
                        ) : (
                            filteredPrompts.map((prompt, index) => (
                                <div
                                    key={prompt.id}
                                    data-index={index}
                                    onClick={() => handleSelect(prompt)}
                                    onMouseEnter={() => setSelectedIndex(index)}
                                    className={cn(
                                        'flex cursor-pointer select-none items-center gap-2 rounded-sm px-2 py-1.5 text-sm outline-none transition-colors',
                                        index === selectedIndex
                                            ? 'bg-primary/15 text-foreground dark:bg-primary/25'
                                            : 'hover:bg-accent hover:text-accent-foreground'
                                    )}
                                >
                                    <Sparkles size={14} className="text-yellow-500 flex-shrink-0" />
                                    <div className="flex-1 min-w-0">
                                        <div className="flex items-center gap-2">
                                            <span className="font-mono text-xs text-primary">/prompts:{prompt.name}</span>
                                        </div>
                                        <p className="text-xs text-gray-500 truncate mt-0.5">{prompt.content}</p>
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
