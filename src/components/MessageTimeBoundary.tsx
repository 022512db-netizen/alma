import { useState } from 'react';
import { localDateKey, messageSendTime } from '@/lib/conversationTime';
import { useI18n } from '@/hooks/useI18n';

export function MessageTimeBoundary({
    message,
    previous,
}: {
    message: { createdAt?: string; timestamp?: string };
    previous?: { createdAt?: string; timestamp?: string };
}) {
    const [expanded, setExpanded] = useState(false);
    const { getCurrentLanguage } = useI18n();
    const locale = getCurrentLanguage();
    const date = messageSendTime(message);
    if (!date) return null;
    const previousDate = previous && messageSendTime(previous);
    const newDay = !previousDate || localDateKey(previousDate) !== localDateKey(date);
    const full = date.toLocaleString(locale, { dateStyle: 'full', timeStyle: 'long' });
    return (
        <div className="mb-2 text-center text-[10px] text-muted-foreground/70">
            {newDay && (
                <div className="my-3 flex items-center gap-3">
                    <span className="h-px flex-1 bg-border/50" />
                    <time dateTime={localDateKey(date)}>{date.toLocaleDateString(locale, { dateStyle: 'long' })}</time>
                    <span className="h-px flex-1 bg-border/50" />
                </div>
            )}
            <button
                type="button"
                className="rounded px-2 py-0.5 hover:bg-muted focus-visible:outline-ring"
                title={full}
                aria-expanded={expanded}
                onClick={() => setExpanded(value => !value)}
            >
                <time dateTime={date.toISOString()}>{expanded ? full : date.toLocaleTimeString(locale, { hour: '2-digit', minute: '2-digit' })}</time>
            </button>
        </div>
    );
}
