import { forwardRef, memo, useMemo } from 'react';
import i18n from '@/lib/i18n';
import type { ChatMessage } from '@/types/chat';
import { ExportMessage } from './ExportMessage';
import { cn } from '@/lib/utils';
import { format } from 'date-fns';

export interface SharePreviewOptions {
    includeHeader?: boolean;
    includeTimestamp?: boolean;
    title?: string;
}

interface SharePreviewProps {
    messages: ChatMessage[];
    selectedIds: Set<string>;
    options?: SharePreviewOptions;
    className?: string;
}

export const SharePreview = memo(
    forwardRef<HTMLDivElement, SharePreviewProps>(function SharePreview({ messages, selectedIds, options = {}, className }, ref) {
        const { includeHeader = true, includeTimestamp = false, title } = options;

        // Filter messages by selected IDs and sort by creation time
        const selectedMessages = useMemo(() => {
            return messages
                .filter(m => selectedIds.has(m.id))
                .sort((a, b) => new Date(a.createdAt || a.timestamp).getTime() - new Date(b.createdAt || b.timestamp).getTime());
        }, [messages, selectedIds]);

        const exportDate = format(new Date(), 'yyyy-MM-dd HH:mm');

        return (
            <div
                ref={ref}
                className={cn('w-[800px] bg-background text-foreground p-8', className)}
                style={{
                    // Ensure consistent rendering for export
                    fontFamily: 'system-ui, -apple-system, BlinkMacSystemFont, "Segoe UI", Roboto, sans-serif',
                }}
            >
                {/* Header */}
                {includeHeader && (
                    <div className="mb-6 pb-4 border-b border-border">
                        <h1 className="text-xl font-semibold text-foreground">{title || 'Conversation'}</h1>
                        <p className="text-sm text-muted-foreground mt-1">
                            Exported on {exportDate} • {selectedMessages.length} message{selectedMessages.length !== 1 ? 's' : ''}
                        </p>
                    </div>
                )}

                {/* Messages */}
                <div>
                    {selectedMessages.map(message => (
                        <ExportMessage key={message.id} message={message} showTimestamp={includeTimestamp} />
                    ))}
                </div>

                {/* Footer */}
                <div className="mt-8 pt-4 border-t border-border">
                    <p className="text-xs text-muted-foreground text-center">{i18n.t('share.generatedBy')}</p>
                </div>
            </div>
        );
    })
);
