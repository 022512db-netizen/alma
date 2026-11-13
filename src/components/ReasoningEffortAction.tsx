import { useCallback, useMemo, memo } from 'react';
import { BanIcon, Lightbulb, Zap } from 'lucide-react';

import { Action } from '@/components/ai-elements/actions';
import { Checkbox } from '@/components/ui/checkbox';
import { HoverCard, HoverCardContent, HoverCardTrigger } from '@/components/ui/hover-card';
import { Switch } from '@/components/ui/switch';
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
    // Fast (priority service tier). The row shows only when onFastChange is
    // given, i.e. the selected model offers the tier.
    fast?: boolean;
    onFastChange?: (fast: boolean) => void;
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

// Effort level names are intentionally NOT localized — always shown in English.
const EFFORT_LABEL: Record<ReasoningEffort, string> = {
    off: 'Off',
    low: 'Low',
    medium: 'Medium',
    high: 'High',
    xhigh: 'Extra High',
    max: 'Max',
    ultra: 'Ultra',
};

const EFFORT_SHORT_LABEL: Record<ReasoningEffort, string> = {
    off: 'Off',
    low: 'Low',
    medium: 'Med',
    high: 'High',
    xhigh: 'XHigh',
    max: 'Max',
    ultra: 'Ultra',
};

export const ReasoningEffortAction = memo(function ReasoningEffortAction({
    value,
    onChange,
    disabled,
    availableEfforts,
    fast,
    onFastChange,
}: ReasoningEffortActionProps) {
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

    const isActive = value !== 'off';
    const showFast = !!onFastChange;
    const fastOn = showFast && !!fast;

    return (
        <HoverCard openDelay={80} closeDelay={120}>
            <HoverCardTrigger asChild>
                <div>
                    <Action
                        label={t('reasoning.button')}
                        disabled={disabled}
                        className={cn('composer-action', isActive || fastOn ? 'text-foreground/85' : 'text-muted-foreground')}
                    >
                        <Lightbulb className="size-4" />
                        {isActive && (
                            <span data-toolbar-label="effort" className="text-[11px] font-medium leading-none">
                                {EFFORT_SHORT_LABEL[value]}
                            </span>
                        )}
                        {fastOn && <Zap className="size-3 fill-current" aria-label={t('reasoning.fast')} />}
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
                        const label = EFFORT_LABEL[option.value];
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
                                            <Lightbulb className={cn('size-4 shrink-0', option.iconClass)} />
                                        )}
                                        <span className="block text-sm font-medium leading-tight text-foreground">{label}</span>
                                    </div>
                                    <span className="block text-xs text-muted-foreground leading-snug">{description}</span>
                                </label>
                            </div>
                        );
                    })}
                </div>
                {showFast && (
                    <div className="shrink-0 border-t px-4 py-2">
                        <div className="flex items-start gap-3 -mx-2 px-2 py-1.5">
                            <label htmlFor="reasoning-fast" className="flex-1 cursor-pointer select-none">
                                <div className="flex items-center gap-2">
                                    <Zap className={cn('size-4 shrink-0', fastOn ? 'fill-current text-foreground' : 'text-muted-foreground')} />
                                    <span className="block text-sm font-medium leading-tight text-foreground">{t('reasoning.fast')}</span>
                                </div>
                                <span className="block text-xs text-muted-foreground leading-snug">{t('reasoning.fastDesc')}</span>
                            </label>
                            <Switch
                                id="reasoning-fast"
                                checked={fastOn}
                                onCheckedChange={checked => onFastChange?.(checked)}
                                disabled={disabled}
                                className="mt-0.5 h-5 w-9 [&>span]:h-4 [&>span]:w-4 [&>span]:data-[state=checked]:translate-x-4"
                            />
                        </div>
                    </div>
                )}
            </HoverCardContent>
        </HoverCard>
    );
});
