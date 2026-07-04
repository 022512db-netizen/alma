import { useCallback, useMemo, memo } from 'react';
import { BanIcon } from 'lucide-react';

import { Action } from '@/components/ai-elements/actions';
import { Reasoning3DIcon } from '@/components/icons/PromptBarIcons';
import { Checkbox } from '@/components/ui/checkbox';
import { HoverCard, HoverCardContent, HoverCardTrigger } from '@/components/ui/hover-card';
import { useI18n } from '@/hooks';
import { cn } from '@/lib/utils';

export type ReasoningEffort = 'off' | 'low' | 'medium' | 'high' | 'xhigh';

type ReasoningEffortActionProps = {
    value: ReasoningEffort;
    onChange: (value: ReasoningEffort) => void;
    disabled?: boolean;
};

const EFFORT_OPTIONS: { value: ReasoningEffort; iconClass?: string }[] = [
    { value: 'off' },
    { value: 'low', iconClass: 'opacity-40' },
    { value: 'medium', iconClass: 'opacity-70' },
    { value: 'high', iconClass: 'opacity-100' },
    { value: 'xhigh', iconClass: 'opacity-100' },
];

export const ReasoningEffortAction = memo(function ReasoningEffortAction({ value, onChange, disabled }: ReasoningEffortActionProps) {
    const { t } = useI18n();

    const handleSelect = useCallback(
        (effort: ReasoningEffort) => {
            onChange(effort);
        },
        [onChange]
    );

    const currentOption = useMemo(() => EFFORT_OPTIONS.find(opt => opt.value === value) || EFFORT_OPTIONS[2], [value]);

    const isActive = value !== 'off';

    // Get short label for trigger button
    const shortLabel = useMemo(() => {
        switch (value) {
            case 'off':
                return '';
            case 'low':
                return 'L';
            case 'medium':
                return 'M';
            case 'high':
                return 'H';
            case 'xhigh':
                return 'XH';
        }
    }, [value]);

    return (
        <HoverCard openDelay={80} closeDelay={120}>
            <HoverCardTrigger asChild>
                <div>
                    <Action
                        label={t('reasoning.button')}
                        disabled={disabled}
                        className={cn(isActive ? 'bg-primary/10 text-primary hover:text-primary focus-visible:text-primary' : 'text-muted-foreground')}
                    >
                        <Reasoning3DIcon className={cn('size-4', currentOption.iconClass)} />
                        {isActive && (
                            <span className="absolute -top-0.5 -right-0.5 rounded-full bg-primary text-primary-foreground text-[8px] leading-none min-w-3 h-3 px-[3px] flex items-center justify-center font-medium">
                                {shortLabel}
                            </span>
                        )}
                    </Action>
                </div>
            </HoverCardTrigger>
            <HoverCardContent
                sideOffset={10}
                align="start"
                collisionPadding={16}
                avoidCollisions
                className="flex w-64 max-h-[var(--radix-hover-card-content-available-height)] flex-col overflow-hidden p-0"
            >
                <div className="shrink-0 border-b px-4 py-3">
                    <p className="text-sm font-medium leading-tight text-foreground">{t('reasoning.button')}</p>
                    <p className="mt-1 text-xs text-muted-foreground leading-snug">{t('reasoning.description')}</p>
                </div>
                <div className="min-h-0 flex-1 overflow-y-auto px-4 py-2 space-y-2">
                    {EFFORT_OPTIONS.map(option => {
                        const isSelected = value === option.value;
                        const label = t(`reasoning.effort.${option.value}`);
                        const description = t(`reasoning.effortDesc.${option.value}`);
                        const checkboxId = `reasoning-effort-${option.value}`;

                        return (
                            <div
                                key={option.value}
                                className="flex gap-3 -mx-2 px-2 py-1.5 rounded-md hover:bg-primary/15 dark:hover:bg-primary/25 transition-colors"
                            >
                                <Checkbox id={checkboxId} checked={isSelected} onCheckedChange={() => handleSelect(option.value)} disabled={disabled} />
                                <label htmlFor={checkboxId} className="flex-1 cursor-pointer select-none">
                                    <div className="flex items-center gap-2">
                                        {option.value === 'off' ? (
                                            <BanIcon className="size-4 text-muted-foreground shrink-0" />
                                        ) : (
                                            <Reasoning3DIcon className={cn('size-4 shrink-0', option.iconClass)} />
                                        )}
                                        <span className="block text-sm font-medium leading-tight text-foreground">{label}</span>
                                    </div>
                                    <span className="block text-xs text-muted-foreground leading-snug">{description}</span>
                                </label>
                            </div>
                        );
                    })}
                </div>
            </HoverCardContent>
        </HoverCard>
    );
});
