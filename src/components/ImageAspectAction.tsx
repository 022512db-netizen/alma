import { useCallback, memo } from 'react';
import { Proportions, Check } from 'lucide-react';

import { Action } from '@/components/ai-elements/actions';
import { HoverCard, HoverCardContent, HoverCardTrigger } from '@/components/ui/hover-card';
import { useI18n } from '@/hooks';
import { cn } from '@/lib/utils';

export interface ImageAspectActionProps {
    /** Aspect ratio: 'auto' | '1:1' | '16:9' | '9:16' | '4:3' | '3:4'. */
    value: string;
    onChange: (value: string) => void;
    disabled?: boolean;
}

const ASPECT_OPTIONS = ['auto', '1:1', '16:9', '9:16', '4:3', '3:4'];

export const ImageAspectAction = memo(function ImageAspectAction({ value, onChange, disabled }: ImageAspectActionProps) {
    const { t } = useI18n();
    const current = value || 'auto';
    const isActive = current !== 'auto';

    const handleSelect = useCallback((v: string) => onChange(v), [onChange]);

    return (
        <HoverCard openDelay={80} closeDelay={120}>
            <HoverCardTrigger asChild>
                <div>
                    <Action
                        label={t('chat.imageAspect.title')}
                        disabled={disabled}
                        className={cn('gap-1', isActive ? 'bg-primary/10 text-primary hover:text-primary focus-visible:text-primary' : 'text-muted-foreground')}
                    >
                        <Proportions className="size-4" />
                        {isActive && <span className="text-[10px] font-medium leading-none">{current}</span>}
                    </Action>
                </div>
            </HoverCardTrigger>
            <HoverCardContent sideOffset={10} align="start" collisionPadding={16} avoidCollisions className="w-56 p-0">
                <div className="border-b px-4 py-3">
                    <p className="text-sm font-medium leading-tight text-foreground">{t('chat.imageAspect.title')}</p>
                    <p className="mt-1 text-xs leading-snug text-muted-foreground">{t('chat.imageAspect.description')}</p>
                </div>
                <div className="space-y-0.5 px-2 py-2">
                    {ASPECT_OPTIONS.map(opt => {
                        const selected = current === opt;
                        return (
                            <button
                                key={opt}
                                type="button"
                                onClick={() => handleSelect(opt)}
                                disabled={disabled}
                                className={cn(
                                    'flex w-full items-center gap-2 rounded-md px-2 py-1.5 text-left text-sm transition-colors hover:bg-primary/15 dark:hover:bg-primary/25',
                                    selected && 'text-primary'
                                )}
                            >
                                <span className="flex-1">{opt === 'auto' ? t('chat.imageAspect.auto') : opt}</span>
                                {selected && <Check className="size-4 shrink-0" />}
                            </button>
                        );
                    })}
                </div>
            </HoverCardContent>
        </HoverCard>
    );
});
