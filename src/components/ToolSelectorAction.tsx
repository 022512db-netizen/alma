import { useCallback, useMemo, useState } from 'react';
import {
    CheckSquareIcon,
    SquareMinusIcon,
    WrenchIcon,
    SparklesIcon,
    FolderOpenIcon,
    TerminalIcon,
    GlobeIcon,
    ListTodoIcon,
    LayoutGridIcon,
    LayoutListIcon,
    FileSearchIcon,
    FileTextIcon,
    FileEditIcon,
    FilePenIcon,
    FileCodeIcon,
    SearchIcon,
    SquareTerminalIcon,
    ScrollTextIcon,
    XCircleIcon,
    ListChecksIcon,
    ClipboardListIcon,
    PlayCircleIcon,
    StopCircleIcon,
    ZapIcon,
    SlashIcon,
    type LucideIcon,
} from 'lucide-react';
import { motion, LayoutGroup } from 'framer-motion';

import { Action } from '@/components/ai-elements/actions';
import { Button } from '@/components/ui/button';
import { Checkbox } from '@/components/ui/checkbox';
import { HoverCard, HoverCardContent, HoverCardTrigger } from '@/components/ui/hover-card';
import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/ui/tooltip';
import { TOOL_GROUPS, ALL_TOOL_KEYS, sortToolKeys, AUTO_TOOL_SELECTION, type ToolKey, type ToolSelectionMode, type ToolGroupId } from '@/constants/tools';
import { useI18n } from '@/hooks';
import { cn } from '@/lib/utils';

/** Map group IDs to their corresponding icons */
const GROUP_ICON_MAP: Record<ToolGroupId, LucideIcon> = {
    workspace: FolderOpenIcon,
    shell: TerminalIcon,
    web: GlobeIcon,
    planning: ListTodoIcon,
};

/** Map tool keys to their corresponding icons */
const TOOL_ICON_MAP: Record<ToolKey, LucideIcon> = {
    // Workspace tools
    Glob: FileSearchIcon,
    Grep: SearchIcon,
    Read: FileTextIcon,
    Edit: FileEditIcon,
    Write: FilePenIcon,
    NotebookEdit: FileCodeIcon,
    // Shell tools
    Bash: SquareTerminalIcon,
    BashOutput: ScrollTextIcon,
    KillShell: XCircleIcon,
    // Web tools
    WebFetch: GlobeIcon,
    WebSearch: SearchIcon,
    // Planning tools
    Task: ListChecksIcon,
    TodoWrite: ClipboardListIcon,
    EnterPlanMode: PlayCircleIcon,
    ExitPlanMode: StopCircleIcon,
    Skill: ZapIcon,
    SlashCommand: SlashIcon,
};

type ToolSelectorActionProps = {
    selectedTools: ToolSelectionMode;
    onChange: (next: ToolSelectionMode) => void;
    disabled?: boolean;
};

export function ToolSelectorAction({ selectedTools, onChange, disabled }: ToolSelectorActionProps) {
    const { t } = useI18n();
    const [isCompactView, setIsCompactView] = useState(false);

    const isAutoMode = selectedTools === AUTO_TOOL_SELECTION;
    const toolsArray = useMemo(() => (isAutoMode ? [] : selectedTools), [isAutoMode, selectedTools]);
    const selectedCount = isAutoMode ? -1 : toolsArray.length;

    const handleToggle = useCallback(
        (tool: ToolKey, value: boolean) => {
            if (isAutoMode) {
                // Switching from auto to manual mode with this tool
                onChange(value ? [tool] : []);
                return;
            }
            if (value && toolsArray.includes(tool)) {
                return;
            }
            if (!value && !toolsArray.includes(tool)) {
                return;
            }
            const next = value ? sortToolKeys([...toolsArray, tool]) : toolsArray.filter(item => item !== tool);
            onChange(next);
        },
        [onChange, toolsArray, isAutoMode]
    );

    const handleSelectAll = useCallback(() => {
        onChange([...ALL_TOOL_KEYS]);
    }, [onChange]);

    const handleClearAll = useCallback(() => {
        if (!isAutoMode && toolsArray.length === 0) return;
        onChange([]);
    }, [onChange, toolsArray, isAutoMode]);

    const handleAutoMode = useCallback(() => {
        onChange(AUTO_TOOL_SELECTION);
    }, [onChange]);

    const handleSelectGroup = useCallback(
        (groupKeys: ToolKey[]) => {
            if (isAutoMode) {
                // Switch from auto to manual with this group
                onChange(sortToolKeys([...groupKeys]));
                return;
            }
            const existing = new Set(toolsArray);
            let changed = false;
            for (const key of groupKeys) {
                if (!existing.has(key)) {
                    existing.add(key);
                    changed = true;
                }
            }
            if (!changed) return;
            onChange(sortToolKeys(Array.from(existing)));
        },
        [onChange, toolsArray, isAutoMode]
    );

    const handleClearGroup = useCallback(
        (groupKeys: ToolKey[]) => {
            if (isAutoMode) return;
            const groupSet = new Set(groupKeys);
            const next = toolsArray.filter(key => !groupSet.has(key));
            if (next.length === toolsArray.length) return;
            onChange(next);
        },
        [onChange, toolsArray, isAutoMode]
    );

    return (
        <HoverCard openDelay={80} closeDelay={120}>
            <HoverCardTrigger asChild>
                <div>
                    <Action
                        label={t('chat.tools.button')}
                        disabled={disabled}
                        className={cn(
                            isAutoMode || selectedCount > 0
                                ? 'bg-primary/10 text-primary hover:text-primary focus-visible:text-primary'
                                : 'text-muted-foreground'
                        )}
                    >
                        {isAutoMode ? <SparklesIcon className="size-4" /> : <WrenchIcon className="size-4" />}
                        {isAutoMode ? (
                            <span className="absolute -top-0.5 -right-0.5 rounded-full bg-primary text-primary-foreground text-[8px] leading-none min-w-3.5 h-3.5 flex items-center justify-center font-medium">
                                A
                            </span>
                        ) : (
                            selectedCount > 0 && (
                                <span className="absolute -top-0.5 -right-0.5 rounded-full bg-primary text-primary-foreground text-[9px] leading-none min-w-3.5 h-3.5 flex items-center justify-center">
                                    {selectedCount}
                                </span>
                            )
                        )}
                    </Action>
                </div>
            </HoverCardTrigger>
            <HoverCardContent className="w-80 p-0 overflow-hidden" sideOffset={10} align="start">
                <div className="border-b px-4 py-3">
                    <div className="flex items-center justify-between">
                        <p className="text-sm font-medium leading-tight text-foreground">{t('chat.tools.button')}</p>
                        <Button
                            size="icon"
                            variant="ghost"
                            type="button"
                            className="size-7"
                            onClick={() => setIsCompactView(!isCompactView)}
                            aria-label={t('chat.tools.switchLayout')}
                        >
                            {isCompactView ? <LayoutListIcon className="size-4" /> : <LayoutGridIcon className="size-4" />}
                        </Button>
                    </div>
                    <p className="mt-1 text-xs text-muted-foreground leading-snug">{t('chat.tools.description')}</p>
                    <div className="mt-2 flex flex-wrap gap-2">
                        <Button size="sm" variant={isAutoMode ? 'default' : 'outline'} type="button" onClick={handleAutoMode}>
                            <SparklesIcon className="size-3.5 mr-1" />
                            {t('chat.tools.auto')}
                        </Button>
                        <Button size="sm" variant="secondary" type="button" onClick={handleSelectAll}>
                            {t('chat.tools.selectAll')}
                        </Button>
                        <Button size="sm" variant="ghost" type="button" onClick={handleClearAll}>
                            {t('chat.tools.clearAll')}
                        </Button>
                    </div>
                    {isAutoMode && <p className="mt-2 text-xs text-primary leading-snug">{t('chat.tools.autoDescription')}</p>}
                </div>
                <LayoutGroup>
                    <div className="relative">
                        <motion.div
                            layout
                            className={cn('h-[260px] overflow-y-auto', isCompactView ? 'p-3' : 'pr-2 py-2')}
                            transition={{ layout: { duration: 0.3, ease: [0.4, 0, 0.2, 1] } }}
                        >
                            {TOOL_GROUPS.map(group => {
                                const groupKeys = group.tools.map(tool => tool.key);
                                const groupAllSelected = !isAutoMode && groupKeys.every(key => toolsArray.includes(key));
                                const groupHasSelection = !isAutoMode && groupKeys.some(key => toolsArray.includes(key));
                                const iconLabel = groupAllSelected ? t('chat.tools.clearGroup') : t('chat.tools.selectGroup');
                                const IconComponent = groupAllSelected ? SquareMinusIcon : CheckSquareIcon;
                                const handleGroupIconClick = () => {
                                    if (groupAllSelected && groupHasSelection) {
                                        handleClearGroup(groupKeys);
                                        return;
                                    }
                                    handleSelectGroup(groupKeys);
                                };
                                const GroupIcon = GROUP_ICON_MAP[group.id];

                                return (
                                    <motion.div
                                        key={group.id}
                                        layout
                                        className={cn(isCompactView ? 'mb-3 last:mb-0' : 'px-4 py-2')}
                                        transition={{ duration: 0.3, ease: [0.4, 0, 0.2, 1] }}
                                    >
                                        {/* Group header */}
                                        <motion.div
                                            layout
                                            className="flex items-center justify-between gap-2"
                                            transition={{ duration: 0.3, ease: [0.4, 0, 0.2, 1] }}
                                        >
                                            <motion.div layout className="flex items-center gap-1.5">
                                                <GroupIcon className={cn('text-muted-foreground', isCompactView ? 'size-3' : 'size-3.5')} />
                                                <p
                                                    className={cn(
                                                        'font-semibold uppercase tracking-wide text-muted-foreground',
                                                        isCompactView ? 'text-[10px]' : 'text-xs'
                                                    )}
                                                >
                                                    {t(group.labelKey)}
                                                </p>
                                            </motion.div>
                                            {!isCompactView && (
                                                <motion.div initial={{ opacity: 0 }} animate={{ opacity: 1 }} transition={{ duration: 0.2, delay: 0.1 }}>
                                                    <Button
                                                        size="icon"
                                                        variant="ghost"
                                                        type="button"
                                                        className="size-7"
                                                        aria-label={iconLabel}
                                                        disabled={disabled}
                                                        onClick={handleGroupIconClick}
                                                    >
                                                        <IconComponent className="size-4" />
                                                    </Button>
                                                </motion.div>
                                            )}
                                        </motion.div>

                                        {/* Tools container */}
                                        <motion.div
                                            layout
                                            className={cn(isCompactView ? 'flex flex-wrap gap-2.5 mt-1.5' : 'mt-2 flex flex-col gap-2')}
                                            transition={{ duration: 0.3, ease: [0.4, 0, 0.2, 1] }}
                                        >
                                            {group.tools.map(tool => {
                                                const checked = !isAutoMode && toolsArray.includes(tool.key);
                                                const ToolIcon = TOOL_ICON_MAP[tool.key];
                                                const checkboxId = `tool-option-${tool.key}`;

                                                return (
                                                    <motion.div
                                                        key={tool.key}
                                                        layout="position"
                                                        className={cn(
                                                            'rounded-md',
                                                            isCompactView && 'transition-[background-color,color,box-shadow] duration-200',
                                                            isCompactView
                                                                ? cn(
                                                                      'flex items-center justify-center size-8',
                                                                      'hover:bg-primary/15 dark:hover:bg-primary/25',
                                                                      checked ? 'bg-primary/20 text-primary ring-1 ring-primary/30' : 'text-muted-foreground'
                                                                  )
                                                                : 'flex gap-3 -mx-2 px-2 py-1.5 hover:bg-primary/15 dark:hover:bg-primary/25'
                                                        )}
                                                        transition={{
                                                            layout: { duration: 0.3, ease: [0.4, 0, 0.2, 1] },
                                                        }}
                                                    >
                                                        {isCompactView ? (
                                                            <Tooltip>
                                                                <TooltipTrigger asChild>
                                                                    <button
                                                                        type="button"
                                                                        disabled={disabled}
                                                                        onClick={() => handleToggle(tool.key, !checked)}
                                                                        className="flex items-center justify-center w-full h-full"
                                                                    >
                                                                        <ToolIcon className="size-4" />
                                                                    </button>
                                                                </TooltipTrigger>
                                                                <TooltipContent side="bottom" className="max-w-48">
                                                                    <p className="font-medium">{t(tool.labelKey)}</p>
                                                                    <p className="text-xs text-muted-foreground">{t(tool.descriptionKey)}</p>
                                                                </TooltipContent>
                                                            </Tooltip>
                                                        ) : (
                                                            <>
                                                                <Checkbox
                                                                    id={checkboxId}
                                                                    checked={checked}
                                                                    onCheckedChange={value => handleToggle(tool.key, value === true)}
                                                                    disabled={disabled}
                                                                />
                                                                <label htmlFor={checkboxId} className="flex-1 cursor-pointer select-none">
                                                                    <span className="block text-sm font-medium leading-tight text-foreground">
                                                                        {t(tool.labelKey)}
                                                                    </span>
                                                                    <span className="block text-xs text-muted-foreground leading-snug">
                                                                        {t(tool.descriptionKey)}
                                                                    </span>
                                                                </label>
                                                            </>
                                                        )}
                                                    </motion.div>
                                                );
                                            })}
                                        </motion.div>
                                    </motion.div>
                                );
                            })}
                        </motion.div>
                        {!isCompactView && (
                            <motion.div
                                initial={{ opacity: 0 }}
                                animate={{ opacity: 1 }}
                                transition={{ duration: 0.2, delay: 0.1 }}
                                className="pointer-events-none absolute bottom-0 left-0 right-0 h-8 bg-gradient-to-t from-popover to-transparent"
                            />
                        )}
                    </div>
                </LayoutGroup>
            </HoverCardContent>
        </HoverCard>
    );
}
