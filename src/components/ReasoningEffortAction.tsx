import { useCallback, useMemo } from 'react';
import { BanIcon, CheckIcon, LightbulbIcon } from 'lucide-react';

import { Action } from '@/components/ai-elements/actions';
import { HoverCard, HoverCardContent, HoverCardTrigger } from '@/components/ui/hover-card';
import { useI18n } from '@/hooks';
import { cn } from '@/lib/utils';

export type ReasoningEffort = 'off' | 'low' | 'medium' | 'high';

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
];

export function ReasoningEffortAction({ value, onChange, disabled }: ReasoningEffortActionProps) {
    const { t } = useI18n();

    const handleSelect = useCallback(
        (effort: ReasoningEffort) => {
            onChange(effort);
        },
        [onChange]
    );

    const currentOption = useMemo(() => EFFORT_OPTIONS.find(opt => opt.value === value) || EFFORT_OPTIONS[2], [value]);

    const tooltipLabel = t(`reasoning.effort.${value}`);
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
        }
    }, [value]);

    return (
        <HoverCard openDelay={80} closeDelay={120}>
            <HoverCardTrigger asChild>
                <div>
                    <Action
                        label={t('reasoning.button')}
                        tooltip={tooltipLabel}
                        disabled={disabled}
                        className={cn(isActive ? 'bg-primary/10 text-primary hover:text-primary focus-visible:text-primary' : 'text-muted-foreground')}
                    >
                        <LightbulbIcon className={cn('size-4', currentOption.iconClass)} />
                        {isActive && (
                            <span className="absolute -top-1 -right-1 rounded-full bg-primary text-primary-foreground text-[10px] leading-none px-1 py-0.5 font-medium">
                                {shortLabel}
                            </span>
                        )}
                    </Action>
                </div>
            </HoverCardTrigger>
            <HoverCardContent className="w-64 p-0" sideOffset={10} align="start">
                <div className="border-b px-4 py-3">
                    <p className="text-sm font-medium leading-tight text-foreground">{t('reasoning.button')}</p>
                    <p className="mt-1 text-xs text-muted-foreground leading-snug">{t('reasoning.description')}</p>
                </div>
                <div className="py-2">
                    {EFFORT_OPTIONS.map(option => {
                        const isSelected = value === option.value;
                        const label = t(`reasoning.effort.${option.value}`);
                        const description = t(`reasoning.effortDesc.${option.value}`);

                        return (
                            <button
                                key={option.value}
                                type="button"
                                disabled={disabled}
                                onClick={() => handleSelect(option.value)}
                                className={cn(
                                    'w-full flex items-center gap-3 px-4 py-2 text-left transition-colors',
                                    'hover:bg-accent focus:bg-accent focus:outline-none',
                                    disabled && 'opacity-50 cursor-not-allowed'
                                )}
                            >
                                <div
                                    className={cn(
                                        'flex size-5 shrink-0 items-center justify-center rounded border',
                                        isSelected ? 'border-primary bg-primary text-primary-foreground' : 'border-muted-foreground/30 bg-background'
                                    )}
                                >
                                    {isSelected && <CheckIcon className="size-3" />}
                                </div>
                                <div className="flex items-center gap-2 flex-1 min-w-0">
                                    {option.value === 'off' ? (
                                        <BanIcon className="size-4 text-muted-foreground shrink-0" />
                                    ) : (
                                        <LightbulbIcon className={cn('size-4 shrink-0', option.iconClass)} />
                                    )}
                                    <div className="flex-1 min-w-0">
                                        <span className="block text-sm font-medium leading-tight text-foreground">{label}</span>
                                        <span className="block text-xs text-muted-foreground leading-snug">{description}</span>
                                    </div>
                                </div>
                            </button>
                        );
                    })}
                </div>
            </HoverCardContent>
        </HoverCard>
    );
}
