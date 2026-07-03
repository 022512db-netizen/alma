import { useCallback, memo } from 'react';
import { Proportions, Check } from 'lucide-react';

import { Action } from '@/components/ai-elements/actions';
import { HoverCard, HoverCardContent, HoverCardTrigger } from '@/components/ui/hover-card';
import { useI18n } from '@/hooks';
import { cn } from '@/lib/utils';

export interface ImageAspectActionProps {
    /** Aspect ratio: 'auto' | '1:1' | '16:9' | '9:16' | '4:3' | '3:4' (more for Grok). */
    value: string;
    onChange: (value: string) => void;
    disabled?: boolean;
    /** Currently selected image model — widens the ratio set for Grok Imagine. */
    model?: string;
}

// Default set, shared by gpt-image / Gemini-family image models.
const ASPECT_OPTIONS = ['auto', '1:1', '16:9', '9:16', '4:3', '3:4'];

// Grok Imagine's full accepted ratio set (from the official Grok CLI). Ordered
// square → landscape → portrait → cinematic so the picker reads naturally.
const GROK_ASPECT_OPTIONS = ['auto', '1:1', '4:3', '3:2', '16:9', '2:1', '20:9', '19.5:9', '3:4', '2:3', '9:16', '1:2', '9:20', '9:19.5'];

function aspectOptionsForModel(model?: string): string[] {
    return model && /grok-imagine/i.test(model) ? GROK_ASPECT_OPTIONS : ASPECT_OPTIONS;
}

export const ImageAspectAction = memo(function ImageAspectAction({ value, onChange, disabled, model }: ImageAspectActionProps) {
    const { t } = useI18n();
    const current = value || 'auto';
    const isActive = current !== 'auto';
    const options = aspectOptionsForModel(model);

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
                <div className="max-h-72 space-y-0.5 overflow-y-auto px-2 py-2">
                    {options.map(opt => {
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
