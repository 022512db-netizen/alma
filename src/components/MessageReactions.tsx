// Emoji reactions on a chat message: a quick-pick popover (hover toolbar
// button, or a long press on touch) and the chips under the bubble. State is
// in src/hooks/useMessageReactions.ts.

import { Smile } from 'lucide-react';
import type { MessageReaction } from 'electron/database-schema';
import { QUICK_REACTIONS } from '@/hooks/useMessageReactions';
import { Button } from '@/components/ui/button';
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover';
import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/ui/tooltip';
import { TwemojiIcon } from '@/components/TwemojiIcon';
import { useI18n } from '@/hooks/useI18n';
import { cn } from '@/lib/utils';

export function ReactionPickerButton({
    open,
    onOpenChange,
    reactions,
    onPick,
}: {
    open: boolean;
    onOpenChange: (open: boolean) => void;
    reactions: MessageReaction[];
    onPick: (emoji: string) => void;
}) {
    const { t } = useI18n();
    return (
        <Popover open={open} onOpenChange={onOpenChange}>
            <Tooltip>
                <TooltipTrigger asChild>
                    <PopoverTrigger asChild>
                        <Button size="icon" variant="ghost" aria-label={t('chat.messageMenu.react')} onClick={e => e.stopPropagation()}>
                            <Smile className="size-3" />
                        </Button>
                    </PopoverTrigger>
                </TooltipTrigger>
                {!open && <TooltipContent>{t('chat.messageMenu.react')}</TooltipContent>}
            </Tooltip>
            <PopoverContent side="top" className="w-auto rounded-full p-1" onClick={e => e.stopPropagation()}>
                <div className="flex items-center gap-0.5" role="group" aria-label={t('chat.messageMenu.react')}>
                    {QUICK_REACTIONS.map(emoji => {
                        const active = reactions.some(r => r.emoji === emoji);
                        return (
                            <button
                                key={emoji}
                                type="button"
                                aria-pressed={active}
                                aria-label={t(active ? 'chat.messageMenu.removeReaction' : 'chat.messageMenu.addReaction', { emoji })}
                                className={cn(
                                    'flex size-8 items-center justify-center rounded-full text-lg transition-transform duration-100 hover:scale-125 hover:bg-muted active:scale-95',
                                    active && 'bg-muted'
                                )}
                                onClick={() => {
                                    onPick(emoji);
                                    onOpenChange(false);
                                }}
                            >
                                <TwemojiIcon emoji={emoji} className="size-5 [&_img]:size-5" />
                            </button>
                        );
                    })}
                </div>
            </PopoverContent>
        </Popover>
    );
}

export function ReactionChips({ reactions, onToggle, alignEnd }: { reactions: MessageReaction[]; onToggle: (emoji: string) => void; alignEnd: boolean }) {
    const { t } = useI18n();
    if (reactions.length === 0) return null;
    return (
        <div className={cn('mt-1.5 flex flex-wrap gap-1 px-2', alignEnd ? 'justify-end' : 'justify-start')}>
            {reactions.map(r => (
                <button
                    key={r.emoji}
                    type="button"
                    aria-pressed
                    aria-label={t('chat.messageMenu.removeReaction', { emoji: r.emoji })}
                    title={t('chat.messageMenu.removeReaction', { emoji: r.emoji })}
                    className="flex h-6 items-center rounded-full border border-primary/30 bg-primary/10 px-2 transition-colors hover:bg-primary/20 active:scale-95"
                    onClick={e => {
                        e.stopPropagation();
                        onToggle(r.emoji);
                    }}
                >
                    <TwemojiIcon emoji={r.emoji} className="size-4 [&_img]:size-4" />
                </button>
            ))}
        </div>
    );
}
