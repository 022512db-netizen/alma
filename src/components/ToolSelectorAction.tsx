import { useCallback, useMemo, useState, useEffect } from 'react';
import {
    CheckSquareIcon,
    SquareMinusIcon,
    WrenchIcon,
    SparklesIcon,
    FolderOpenIcon,
    TerminalIcon,
    GlobeIcon,
    ListTodoIcon,
    AppleIcon,
    type LucideIcon,
} from 'lucide-react';

import { Action } from '@/components/ai-elements/actions';
import { Button } from '@/components/ui/button';
import { Checkbox } from '@/components/ui/checkbox';
import { HoverCard, HoverCardContent, HoverCardTrigger } from '@/components/ui/hover-card';
import { getToolGroups, getAllToolKeys, sortToolKeys, AUTO_TOOL_SELECTION, type ToolKey, type ToolSelectionMode, type ToolGroupId } from '@/constants/tools';
import { useI18n } from '@/hooks';
import { cn } from '@/lib/utils';

/** Map group IDs to their corresponding icons */
const GROUP_ICON_MAP: Record<ToolGroupId, LucideIcon> = {
    workspace: FolderOpenIcon,
    shell: TerminalIcon,
    web: GlobeIcon,
    planning: ListTodoIcon,
    system: AppleIcon,
};

type ToolSelectorActionProps = {
    selectedTools: ToolSelectionMode;
    onChange: (next: ToolSelectionMode) => void;
    disabled?: boolean;
};

export function ToolSelectorAction({ selectedTools, onChange, disabled }: ToolSelectorActionProps) {
    const { t } = useI18n();
    const [platform, setPlatform] = useState<string | undefined>(undefined);

    useEffect(() => {
        const initializePlatform = async () => {
            if (window.platform) {
                const platformName = await window.platform.get();
                setPlatform(platformName);
            }
        };
        initializePlatform();
    }, []);

    const toolGroups = useMemo(() => getToolGroups(platform), [platform]);
    const allToolKeys = useMemo(() => getAllToolKeys(platform), [platform]);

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
        onChange([...allToolKeys]);
    }, [onChange, allToolKeys]);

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
            <HoverCardContent className="w-80 p-0" sideOffset={10} align="start">
                <div className="border-b px-4 py-3">
                    <p className="text-sm font-medium leading-tight text-foreground">{t('chat.tools.button')}</p>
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
                <div className="max-h-64 overflow-y-auto pr-2">
                    <div className="py-2">
                        {toolGroups.map(group => {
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
                                <div key={group.id} className="px-4 py-2">
                                    <div className="flex items-center justify-between gap-2">
                                        <div className="flex items-center gap-1.5">
                                            <GroupIcon className="size-3.5 text-muted-foreground" />
                                            <p className="text-xs font-semibold uppercase tracking-wide text-muted-foreground">{t(group.labelKey)}</p>
                                        </div>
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
                                    </div>
                                    <div className="mt-2 space-y-2">
                                        {group.tools.map(tool => {
                                            const checkboxId = `tool-option-${tool.key}`;
                                            const checked = !isAutoMode && toolsArray.includes(tool.key);
                                            return (
                                                <div
                                                    key={tool.key}
                                                    className="flex gap-3 -mx-2 px-2 py-1.5 rounded-md hover:bg-primary/15 dark:hover:bg-primary/25 transition-colors"
                                                >
                                                    <Checkbox
                                                        id={checkboxId}
                                                        checked={checked}
                                                        onCheckedChange={value => handleToggle(tool.key, value === true)}
                                                        disabled={disabled}
                                                    />
                                                    <label htmlFor={checkboxId} className="flex-1 cursor-pointer select-none">
                                                        <span className="block text-sm font-medium leading-tight text-foreground">{t(tool.labelKey)}</span>
                                                        <span className="block text-xs text-muted-foreground leading-snug">{t(tool.descriptionKey)}</span>
                                                    </label>
                                                </div>
                                            );
                                        })}
                                    </div>
                                </div>
                            );
                        })}
                    </div>
                </div>
            </HoverCardContent>
        </HoverCard>
    );
}
