import { useCallback, useMemo, memo } from 'react';
import { BanIcon } from 'lucide-react';

import { Action } from '@/components/ai-elements/actions';
import { Reasoning3DIcon } from '@/components/icons/PromptBarIcons';
import { Checkbox } from '@/components/ui/checkbox';
import { HoverCard, HoverCardContent, HoverCardTrigger } from '@/components/ui/hover-card';
import { useI18n } from '@/hooks';
import { cn } from '@/lib/utils';

export type ReasoningEffort = 'off' | 'low' | 'medium' | 'high' | 'xhigh' | 'max' | 'ultra';

type ReasoningEffortActionProps = {
    value: ReasoningEffort;
    onChange: (value: ReasoningEffort) => void;
    disabled?: boolean;
    // The non-off efforts the selected model supports. When provided, the selector
    // renders exactly these (plus Off) — so max/ultra appear only for models like
    // gpt-5.6-* that declare them. Falls back to the standard set otherwise.
    availableEfforts?: ReasoningEffort[];
};

// Standard efforts shown for models that don't declare their supported levels.
const DEFAULT_REASONING_EFFORTS: ReasoningEffort[] = ['low', 'medium', 'high', 'xhigh'];

const EFFORT_ICON_CLASS: Record<Exclude<ReasoningEffort, 'off'>, string> = {
    low: 'opacity-40',
    medium: 'opacity-70',
    high: 'opacity-100',
    xhigh: 'opacity-100',
    max: 'opacity-100',
    ultra: 'opacity-100',
};

export const ReasoningEffortAction = memo(function ReasoningEffortAction({ value, onChange, disabled, availableEfforts }: ReasoningEffortActionProps) {
    const { t } = useI18n();

    const handleSelect = useCallback(
        (effort: ReasoningEffort) => {
            onChange(effort);
        },
        [onChange]
    );

    // Build the option list from the model's supported efforts (Off always first).
    const options = useMemo<{ value: ReasoningEffort; iconClass?: string }[]>(() => {
        const efforts = availableEfforts && availableEfforts.length ? availableEfforts : DEFAULT_REASONING_EFFORTS;
        return [{ value: 'off' as ReasoningEffort }, ...efforts.map(e => ({ value: e, iconClass: EFFORT_ICON_CLASS[e as Exclude<ReasoningEffort, 'off'>] }))];
    }, [availableEfforts]);

    const currentOption = useMemo(() => options.find(opt => opt.value === value) || options[0], [options, value]);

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
            case 'max':
                return 'MX';
            case 'ultra':
                return 'UL';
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
                    {options.map(option => {
                        const isSelected = value === option.value;
                        const label = t(`reasoning.effort.${option.value}`);
                        const description = t(`reasoning.effortDesc.${option.value}`);
                        const checkboxId = `reasoning-effort-${option.value}`;

                        return (
                            <div key={option.value} className="flex gap-3 -mx-2 px-2 py-1.5 rounded-md hover:bg-muted/50 transition-colors">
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
