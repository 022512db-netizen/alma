import { memo, useCallback } from 'react';
import type { ChatMessage } from '@/types/chat';
import { Checkbox } from '@/components/ui/checkbox';
import { Button } from '@/components/ui/button';
import { OverflowContainer } from '@/components/ui/overflow-container';
import { cn } from '@/lib/utils';
import { useI18n } from '@/hooks';

interface MessageSelectorProps {
    messages: ChatMessage[];
    selectedIds: Set<string>;
    onSelectionChange: (ids: Set<string>) => void;
}

// Type guard for text parts
function isTextPart(part: unknown): part is { type: 'text'; text: string } {
    return typeof part === 'object' && part !== null && (part as { type?: string }).type === 'text';
}

// Extract preview text from message
function getPreviewText(message: ChatMessage, maxLength: number = 80): string {
    const parts = message.message.parts;
    if (!parts || parts.length === 0) {
        return '[Empty message]';
    }

    const textParts = parts.filter(isTextPart);
    if (textParts.length === 0) {
        return '[Media content]';
    }

    const fullText = textParts.map(p => p.text).join(' ');
    // Remove markdown formatting for preview
    const cleanText = fullText
        .replace(/```[\s\S]*?```/g, '[code]')
        .replace(/`[^`]+`/g, '[code]')
        .replace(/\[([^\]]+)\]\([^)]+\)/g, '$1')
        .replace(/[#*_~]/g, '')
        .replace(/\n+/g, ' ')
        .trim();

    return cleanText.slice(0, maxLength) + (cleanText.length > maxLength ? '...' : '');
}

export const MessageSelector = memo(function MessageSelector({ messages, selectedIds, onSelectionChange }: MessageSelectorProps) {
    const { t } = useI18n();

    const handleSelectAll = useCallback(() => {
        onSelectionChange(new Set(messages.map(m => m.id)));
    }, [messages, onSelectionChange]);

    const handleDeselectAll = useCallback(() => {
        onSelectionChange(new Set());
    }, [onSelectionChange]);

    const handleToggle = useCallback(
        (messageId: string) => {
            const newSelection = new Set(selectedIds);
            if (newSelection.has(messageId)) {
                newSelection.delete(messageId);
            } else {
                newSelection.add(messageId);
            }
            onSelectionChange(newSelection);
        },
        [selectedIds, onSelectionChange]
    );

    const allSelected = messages.length > 0 && selectedIds.size === messages.length;
    const noneSelected = selectedIds.size === 0;

    return (
        <div className="flex flex-col gap-3">
            <div className="flex items-center justify-between">
                <span className="text-sm text-muted-foreground">{t('share.selectMessages', { selected: selectedIds.size, total: messages.length })}</span>
                <div className="flex gap-2">
                    <Button variant="outline" size="sm" onClick={handleSelectAll} disabled={allSelected}>
                        {t('share.selectAll')}
                    </Button>
                    <Button variant="outline" size="sm" onClick={handleDeselectAll} disabled={noneSelected}>
                        {t('share.deselectAll')}
                    </Button>
                </div>
            </div>

            <OverflowContainer className="h-[200px] rounded-md border">
                <div className="p-2 space-y-1">
                    {messages.map(message => {
                        const isUser = message.message.role === 'user';
                        const isSelected = selectedIds.has(message.id);
                        const preview = getPreviewText(message);

                        return (
                            <label
                                key={message.id}
                                className={cn(
                                    'flex items-start gap-3 p-2 rounded-md cursor-pointer transition-colors',
                                    'hover:bg-muted',
                                    isSelected && 'bg-muted/50'
                                )}
                            >
                                <Checkbox checked={isSelected} onCheckedChange={() => handleToggle(message.id)} className="mt-0.5" />
                                <div className="flex-1 min-w-0">
                                    <div className={cn('text-xs font-medium mb-0.5', isUser ? 'text-primary' : 'text-muted-foreground')}>
                                        {isUser ? t('share.user') : t('share.assistant')}
                                    </div>
                                    <div className="text-sm text-foreground/80 truncate">{preview}</div>
                                </div>
                            </label>
                        );
                    })}
                </div>
            </OverflowContainer>
        </div>
    );
});
