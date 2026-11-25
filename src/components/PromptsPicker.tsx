import { useMemo, useEffect, useState, useCallback, useRef } from 'react';
import { Popover, PopoverContent, PopoverAnchor } from '@/components/ui/popover';
import { usePrompts, useI18n, type PluginCommand } from '@/hooks';
import { Sparkles, Terminal, Plug, Wand2 } from 'lucide-react';
import { cn } from '@/lib/utils';
import type { Prompt } from '@/types/prompt';
import type { ACPAvailableCommand } from '@/types/acp';
import type { Skill } from '@/types/skill';

/**
 * Built-in command definition
 */
export interface BuiltInCommand {
    id: string;
    description: string;
}

/**
 * Unified item type for the picker (can be either a prompt, an ACP command, a plugin command, or a built-in command)
 */
type PickerItem =
    | { type: 'prompt'; data: Prompt }
    | { type: 'acp-command'; data: ACPAvailableCommand }
    | { type: 'plugin-command'; data: PluginCommand }
    | { type: 'built-in-command'; data: BuiltInCommand }
    | { type: 'skill'; data: Skill };

export interface PromptSelectResult {
    type: 'prompt';
    prompt: Prompt;
}

export interface ACPCommandSelectResult {
    type: 'acp-command';
    command: ACPAvailableCommand;
}

export interface PluginCommandSelectResult {
    type: 'plugin-command';
    command: PluginCommand;
}

export interface BuiltInCommandSelectResult {
    type: 'built-in-command';
    command: BuiltInCommand;
}

export interface SkillSelectResult {
    type: 'skill';
    skill: Skill;
}

export type PickerSelectResult = PromptSelectResult | ACPCommandSelectResult | PluginCommandSelectResult | BuiltInCommandSelectResult | SkillSelectResult;

export interface PromptsPickerProps {
    open: boolean;
    onOpenChange: (open: boolean) => void;
    onSelect: (result: PickerSelectResult) => void;
    searchValue: string;
    /** ACP commands from the current provider (if ACP) */
    acpCommands?: ACPAvailableCommand[];
    /** Plugin commands */
    pluginCommands?: PluginCommand[];
    /** Built-in commands */
    builtInCommands?: BuiltInCommand[];
    /** Enabled skills */
    skills?: Skill[];
    /** Alma's saved prompts; off where they mean nothing, as in a herdr pane's composer. */
    includePrompts?: boolean;
}

const NO_PROMPTS: Prompt[] = [];

export function PromptsPicker({
    open,
    onOpenChange,
    onSelect,
    searchValue,
    acpCommands = [],
    pluginCommands = [],
    builtInCommands = [],
    skills = [],
    includePrompts = true,
}: PromptsPickerProps) {
    const { t } = useI18n();
    const { prompts: savedPrompts } = usePrompts();
    const prompts = includePrompts ? savedPrompts : NO_PROMPTS;
    const [selectedIndex, setSelectedIndex] = useState(0);
    const listRef = useRef<HTMLDivElement>(null);

    // Combine and filter prompts, ACP commands, plugin commands, and built-in commands based on search value
    const filteredItems = useMemo((): PickerItem[] => {
        const search = searchValue.toLowerCase();

        // Filter built-in commands
        const filteredBuiltInCommands: PickerItem[] = builtInCommands
            .filter(c => !searchValue || c.id.toLowerCase().includes(search) || c.description.toLowerCase().includes(search))
            .map(c => ({ type: 'built-in-command' as const, data: c }));

        // Filter prompts. The slash query keeps its namespace (e.g. "prompts:desi"), so also match
        // the namespaced "prompts:<name>", and rank name/prefix matches above body-text matches.
        // Without this, a prompt whose *body* merely mentions another command (e.g. it contains the
        // literal "/prompts:design") outranks — or even hides — the prompt whose *name* is the
        // obvious prefix match ("design" for "desi"), since the bare name never matches the
        // namespaced query.
        const bareSearch = search.replace(/^prompts:/, '');
        const scorePrompt = (name: string, content: string): number => {
            if (!searchValue) return 0;
            const n = name.toLowerCase();
            const namespaced = `prompts:${n}`;
            if (n.startsWith(bareSearch) || namespaced.startsWith(search)) return 0; // name prefix — best
            if (n.includes(bareSearch) || namespaced.includes(search)) return 1; // name substring
            if (content.toLowerCase().includes(search) || content.toLowerCase().includes(bareSearch)) return 2; // body only
            return 3; // no match
        };
        const filteredPrompts: PickerItem[] = prompts
            .map(p => ({ p, score: scorePrompt(p.name, p.content) }))
            .filter(x => x.score < 3)
            .sort((a, b) => a.score - b.score)
            .map(x => ({ type: 'prompt' as const, data: x.p }));

        // Filter ACP commands
        const filteredACPCommands: PickerItem[] = acpCommands
            .filter(c => !searchValue || c.name.toLowerCase().includes(search) || c.description.toLowerCase().includes(search))
            .map(c => ({ type: 'acp-command' as const, data: c }));

        // Filter plugin commands
        const filteredPluginCommands: PickerItem[] = pluginCommands
            .filter(
                c =>
                    !searchValue ||
                    c.id.toLowerCase().includes(search) ||
                    c.title?.toLowerCase().includes(search) ||
                    c.description?.toLowerCase().includes(search)
            )
            .map(c => ({ type: 'plugin-command' as const, data: c }));

        // Filter skills
        const filteredSkills: PickerItem[] = skills
            .filter(
                s =>
                    !searchValue ||
                    s.name.toLowerCase().includes(search) ||
                    s.description.toLowerCase().includes(search) ||
                    `skills:${s.name}`.toLowerCase().includes(search)
            )
            .map(s => ({ type: 'skill' as const, data: s }));

        // Show built-in commands first, then ACP commands, then plugin commands, then skills, then prompts
        return [...filteredBuiltInCommands, ...filteredACPCommands, ...filteredPluginCommands, ...filteredSkills, ...filteredPrompts];
    }, [prompts, acpCommands, pluginCommands, builtInCommands, skills, searchValue]);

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
            } else if (item.type === 'acp-command') {
                onSelect({ type: 'acp-command', command: item.data });
            } else if (item.type === 'plugin-command') {
                onSelect({ type: 'plugin-command', command: item.data });
            } else if (item.type === 'skill') {
                onSelect({ type: 'skill', skill: item.data });
            } else {
                onSelect({ type: 'built-in-command', command: item.data });
            }
            onOpenChange(false);
        },
        [onSelect, onOpenChange]
    );

    const nothingToShow =
        prompts.length === 0 && acpCommands.length === 0 && pluginCommands.length === 0 && builtInCommands.length === 0 && skills.length === 0;

    // Handle keyboard navigation
    useEffect(() => {
        if (!open || nothingToShow) return;

        const handleKeyDown = (e: KeyboardEvent) => {
            // IME-safe: don't hijack the Enter/arrows that drive an active
            // input-method composition (see ReferencePicker for the rationale).
            if (e.isComposing || e.keyCode === 229) return;
            // Esc closes the list even when nothing matches ("No prompts").
            if (e.key === 'Escape') {
                e.preventDefault();
                e.stopPropagation();
                onOpenChange(false);
                return;
            }
            if (filteredItems.length === 0) return;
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
    }, [open, nothingToShow, onOpenChange, filteredItems, selectedIndex, handleSelect]);

    // Don't render if there are no items to show
    if (nothingToShow) {
        return null;
    }

    // Determine header text based on what we're showing
    const hasCommands = acpCommands.length > 0 || pluginCommands.length > 0 || builtInCommands.length > 0;
    const hasPrompts = prompts.length > 0;
    const hasSkills = skills.length > 0;
    let headerText: string;
    if (hasCommands && hasPrompts && hasSkills) {
        headerText = t('chat.commandsPromptsAndSkills');
    } else if (hasCommands && hasSkills) {
        headerText = t('chat.commandsAndSkills');
    } else if (hasPrompts && hasSkills) {
        headerText = t('chat.promptsAndSkills');
    } else if (hasCommands && hasPrompts) {
        headerText = t('chat.commandsAndPrompts');
    } else if (hasSkills) {
        headerText = t('chat.skills.title');
    } else if (hasCommands) {
        headerText = t('chat.commands');
    } else {
        headerText = t('settings.prompts.title');
    }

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
                                    key={
                                        item.type === 'prompt'
                                            ? `prompt-${item.data.id}`
                                            : item.type === 'acp-command'
                                              ? `acp-${item.data.name}`
                                              : item.type === 'plugin-command'
                                                ? `plugin-${item.data.id}`
                                                : item.type === 'skill'
                                                  ? `skill-${item.data.id}`
                                                  : `builtin-${item.data.id}`
                                    }
                                    data-index={index}
                                    onClick={() => handleSelect(item)}
                                    onMouseEnter={() => setSelectedIndex(index)}
                                    className={cn(
                                        'flex cursor-pointer select-none items-center gap-2 rounded-sm px-2 py-1.5 text-sm outline-none transition-colors',
                                        index === selectedIndex ? 'bg-foreground/10 text-foreground' : 'hover:bg-foreground/5 hover:text-foreground'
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
                                    ) : item.type === 'acp-command' ? (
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
                                    ) : item.type === 'plugin-command' ? (
                                        <>
                                            <Plug size={14} className="text-blue-500 flex-shrink-0" />
                                            <div className="flex-1 min-w-0">
                                                <div className="flex items-center gap-2">
                                                    <span className="font-mono text-xs text-primary">/{item.data.id}</span>
                                                </div>
                                                <p className="text-xs text-gray-500 truncate mt-0.5">
                                                    {item.data.description || item.data.title || 'Plugin command'}
                                                </p>
                                            </div>
                                        </>
                                    ) : item.type === 'skill' ? (
                                        <>
                                            <Wand2 size={14} className="text-purple-500 flex-shrink-0" />
                                            <div className="flex-1 min-w-0">
                                                <div className="flex items-center gap-2">
                                                    <span className="font-mono text-xs text-primary">/skills:{item.data.name}</span>
                                                </div>
                                                <p className="text-xs text-gray-500 truncate mt-0.5">{item.data.description}</p>
                                            </div>
                                        </>
                                    ) : (
                                        <>
                                            <Terminal size={14} className="text-green-500 flex-shrink-0" />
                                            <div className="flex-1 min-w-0">
                                                <div className="flex items-center gap-2">
                                                    <span className="font-mono text-xs text-primary">/{item.data.id}</span>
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
