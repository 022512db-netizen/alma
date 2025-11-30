import { useCallback } from 'react';
import { WrenchIcon } from 'lucide-react';

import { Action } from '@/components/ai-elements/actions';
import { Button } from '@/components/ui/button';
import { Checkbox } from '@/components/ui/checkbox';
import { HoverCard, HoverCardContent, HoverCardTrigger } from '@/components/ui/hover-card';
import { TOOL_GROUPS, ALL_TOOL_KEYS, sortToolKeys, type ToolKey } from '@/constants/tools';
import { useI18n } from '@/hooks';
import { cn } from '@/lib/utils';

type ToolSelectorActionProps = {
    selectedTools: ToolKey[];
    onChange: (next: ToolKey[]) => void;
    disabled?: boolean;
};

export function ToolSelectorAction({ selectedTools, onChange, disabled }: ToolSelectorActionProps) {
    const { t } = useI18n();
    const selectedCount = selectedTools.length;

    const handleToggle = useCallback(
        (tool: ToolKey, value: boolean) => {
            if (value && selectedTools.includes(tool)) {
                return;
            }
            if (!value && !selectedTools.includes(tool)) {
                return;
            }
            const next = value ? sortToolKeys([...selectedTools, tool]) : selectedTools.filter(item => item !== tool);
            onChange(next);
        },
        [onChange, selectedTools]
    );

    const handleSelectAll = useCallback(() => {
        onChange([...ALL_TOOL_KEYS]);
    }, [onChange]);

    const handleClearAll = useCallback(() => {
        if (selectedTools.length === 0) return;
        onChange([]);
    }, [onChange, selectedTools]);

    const tooltipLabel = selectedCount > 0 ? t('chat.tools.someSelected', { count: selectedCount }) : t('chat.tools.noneSelected');

    return (
        <HoverCard openDelay={80} closeDelay={120}>
            <HoverCardTrigger asChild>
                <div>
                    <Action
                        label={t('chat.tools.button')}
                        tooltip={tooltipLabel}
                        disabled={disabled}
                        className={cn(selectedCount > 0 ? 'bg-primary/10 text-primary hover:text-primary focus-visible:text-primary' : 'text-muted-foreground')}
                    >
                        <WrenchIcon className="size-4" />
                        {selectedCount > 0 && (
                            <span className="absolute -top-1 -right-1 rounded-full bg-primary text-primary-foreground text-[10px] leading-none px-1 py-0.5">
                                {selectedCount}
                            </span>
                        )}
                    </Action>
                </div>
            </HoverCardTrigger>
            <HoverCardContent className="w-80 p-0" sideOffset={10} align="start">
                <div className="border-b px-4 py-3">
                    <p className="text-sm font-medium leading-tight text-foreground">{t('chat.tools.button')}</p>
                    <p className="mt-1 text-xs text-muted-foreground leading-snug">{t('chat.tools.description')}</p>
                    <div className="mt-2 flex gap-2">
                        <Button size="sm" variant="secondary" type="button" onClick={handleSelectAll}>
                            {t('chat.tools.selectAll')}
                        </Button>
                        <Button size="sm" variant="ghost" type="button" onClick={handleClearAll}>
                            {t('chat.tools.clearAll')}
                        </Button>
                    </div>
                </div>
                <div className="max-h-64 overflow-y-auto pr-2">
                    <div className="py-2">
                        {TOOL_GROUPS.map(group => (
                            <div key={group.id} className="px-4 py-2">
                                <p className="text-xs font-semibold uppercase tracking-wide text-muted-foreground">{t(group.labelKey)}</p>
                                <div className="mt-2 space-y-2">
                                    {group.tools.map(tool => {
                                        const checkboxId = `tool-option-${tool.key}`;
                                        const checked = selectedTools.includes(tool.key);
                                        return (
                                            <div key={tool.key} className="flex gap-3">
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
                        ))}
                    </div>
                </div>
            </HoverCardContent>
        </HoverCard>
    );
}
