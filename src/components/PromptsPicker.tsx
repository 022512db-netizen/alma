import { useMemo, useEffect, useState, useCallback, useRef } from 'react';
import { Popover, PopoverContent, PopoverAnchor } from '@/components/ui/popover';
import { usePrompts, useI18n } from '@/hooks';
import { Sparkles, Terminal } from 'lucide-react';
import { cn } from '@/lib/utils';
import type { Prompt } from '@/types/prompt';
import type { ACPAvailableCommand } from '@/types/acp';

/**
 * Unified item type for the picker (can be either a prompt or an ACP command)
 */
type PickerItem = { type: 'prompt'; data: Prompt } | { type: 'acp-command'; data: ACPAvailableCommand };

export interface PromptSelectResult {
    type: 'prompt';
    prompt: Prompt;
}

export interface ACPCommandSelectResult {
    type: 'acp-command';
    command: ACPAvailableCommand;
}

export type PickerSelectResult = PromptSelectResult | ACPCommandSelectResult;

export interface PromptsPickerProps {
    open: boolean;
    onOpenChange: (open: boolean) => void;
    onSelect: (result: PickerSelectResult) => void;
    searchValue: string;
    /** ACP commands from the current provider (if ACP) */
    acpCommands?: ACPAvailableCommand[];
}

export function PromptsPicker({ open, onOpenChange, onSelect, searchValue, acpCommands = [] }: PromptsPickerProps) {
    const { t } = useI18n();
    const { prompts } = usePrompts();
    const [selectedIndex, setSelectedIndex] = useState(0);
    const listRef = useRef<HTMLDivElement>(null);

    // Combine and filter prompts and ACP commands based on search value
    const filteredItems = useMemo((): PickerItem[] => {
        const search = searchValue.toLowerCase();

        // Filter prompts
        const filteredPrompts: PickerItem[] = prompts
            .filter(p => !searchValue || p.name.toLowerCase().includes(search) || p.content.toLowerCase().includes(search))
            .map(p => ({ type: 'prompt' as const, data: p }));

        // Filter ACP commands
        const filteredCommands: PickerItem[] = acpCommands
            .filter(c => !searchValue || c.name.toLowerCase().includes(search) || c.description.toLowerCase().includes(search))
            .map(c => ({ type: 'acp-command' as const, data: c }));

        // Show ACP commands first (they're more relevant for ACP sessions), then prompts
        return [...filteredCommands, ...filteredPrompts];
    }, [prompts, acpCommands, searchValue]);

    // Reset selection when filtered list changes or picker opens
    useEffect(() => {
        if (open) {
            setSelectedIndex(0);
        }
    }, [open, filteredItems.length]);

    // Scroll selected item into view
    useEffect(() => {
        if (!open || !listRef.current) return;
        const selectedItem = listRef.current.querySelector(`[data-index="${selectedIndex}"]`);
        if (selectedItem) {
            selectedItem.scrollIntoView({ block: 'nearest' });
        }
    }, [open, selectedIndex]);

    const handleSelect = useCallback(
        (item: PickerItem) => {
            if (item.type === 'prompt') {
                onSelect({ type: 'prompt', prompt: item.data });
            } else {
                onSelect({ type: 'acp-command', command: item.data });
            }
            onOpenChange(false);
        },
        [onSelect, onOpenChange]
    );

    // Handle keyboard navigation
    useEffect(() => {
        if (!open || filteredItems.length === 0) return;

        const handleKeyDown = (e: KeyboardEvent) => {
            // Ctrl+N or ArrowDown: move down
            if (e.key === 'ArrowDown' || (e.ctrlKey && e.key === 'n')) {
                e.preventDefault();
                e.stopPropagation();
                setSelectedIndex(prev => (prev + 1) % filteredItems.length);
                return;
            }
            // Ctrl+P or ArrowUp: move up
            if (e.key === 'ArrowUp' || (e.ctrlKey && e.key === 'p')) {
                e.preventDefault();
                e.stopPropagation();
                setSelectedIndex(prev => (prev - 1 + filteredItems.length) % filteredItems.length);
                return;
            }

            switch (e.key) {
                case 'Enter':
                    e.preventDefault();
                    e.stopPropagation();
                    if (filteredItems[selectedIndex]) {
                        handleSelect(filteredItems[selectedIndex]);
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
                        setSelectedIndex(prev => (prev - 1 + filteredItems.length) % filteredItems.length);
                    } else {
                        setSelectedIndex(prev => (prev + 1) % filteredItems.length);
                    }
                    break;
            }
        };

        // Use capture phase to intercept events before textarea
        document.addEventListener('keydown', handleKeyDown, true);
        return () => document.removeEventListener('keydown', handleKeyDown, true);
    }, [open, onOpenChange, filteredItems, selectedIndex, handleSelect]);

    // Don't render if there are no items to show
    if (prompts.length === 0 && acpCommands.length === 0) {
        return null;
    }

    // Determine header text based on what we're showing
    const hasCommands = acpCommands.length > 0;
    const hasPrompts = prompts.length > 0;
    const headerText = hasCommands && hasPrompts ? t('chat.commandsAndPrompts') : hasCommands ? t('chat.commands') : t('settings.prompts.title');

    return (
        <Popover open={open} onOpenChange={onOpenChange}>
            <PopoverAnchor asChild>
                <span className="absolute bottom-full left-0" />
            </PopoverAnchor>
            <PopoverContent
                className="w-[320px] p-0"
                side="top"
                align="start"
                sideOffset={8}
                onOpenAutoFocus={e => e.preventDefault()}
                onCloseAutoFocus={e => e.preventDefault()}
            >
                <div className="overflow-hidden rounded-md border bg-popover text-popover-foreground">
                    <div className="px-2 py-1.5 text-xs font-medium text-muted-foreground">{headerText}</div>
                    <div ref={listRef} className="max-h-[240px] overflow-y-auto p-1">
                        {filteredItems.length === 0 ? (
                            <div className="py-4 text-center text-sm text-gray-500">{t('settings.prompts.noPrompts')}</div>
                        ) : (
                            filteredItems.map((item, index) => (
                                <div
                                    key={item.type === 'prompt' ? `prompt-${item.data.id}` : `cmd-${item.data.name}`}
                                    data-index={index}
                                    onClick={() => handleSelect(item)}
                                    onMouseEnter={() => setSelectedIndex(index)}
                                    className={cn(
                                        'flex cursor-pointer select-none items-center gap-2 rounded-sm px-2 py-1.5 text-sm outline-none transition-colors',
                                        index === selectedIndex
                                            ? 'bg-primary/15 text-foreground dark:bg-primary/25'
                                            : 'hover:bg-accent hover:text-accent-foreground'
                                    )}
                                >
                                    {item.type === 'prompt' ? (
                                        <>
                                            <Sparkles size={14} className="text-yellow-500 flex-shrink-0" />
                                            <div className="flex-1 min-w-0">
                                                <div className="flex items-center gap-2">
                                                    <span className="font-mono text-xs text-primary">/prompts:{item.data.name}</span>
                                                </div>
                                                <p className="text-xs text-gray-500 truncate mt-0.5">{item.data.content}</p>
                                            </div>
                                        </>
                                    ) : (
                                        <>
                                            <Terminal size={14} className="text-muted-foreground flex-shrink-0" />
                                            <div className="flex-1 min-w-0">
                                                <div className="flex items-center gap-2">
                                                    <span className="font-mono text-xs text-primary">/{item.data.name}</span>
                                                    {item.data.input?.hint && (
                                                        <span className="text-xs text-muted-foreground italic">&lt;{item.data.input.hint}&gt;</span>
                                                    )}
                                                </div>
                                                <p className="text-xs text-gray-500 truncate mt-0.5">{item.data.description}</p>
                                            </div>
                                        </>
                                    )}
                                </div>
                            ))
                        )}
                    </div>
                </div>
            </PopoverContent>
        </Popover>
    );
}
