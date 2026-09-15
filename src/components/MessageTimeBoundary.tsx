import { localDateKey, messageSendTime } from '@/lib/conversationTime';
import { useI18n } from '@/hooks/useI18n';

/**
 * Calendar divider between two consecutive messages sent on different days.
 * The first message of a thread gets none — a divider above nothing is just
 * noise. Per-message send times live on the card's hover toolbar instead.
 */
export function MessageTimeBoundary({
    message,
    previous,
}: {
    message: { createdAt?: string; timestamp?: string };
    previous?: { createdAt?: string; timestamp?: string };
}) {
    const { getCurrentLanguage } = useI18n();
    const locale = getCurrentLanguage();
    const date = messageSendTime(message);
    const previousDate = previous && messageSendTime(previous);
    if (!date || !previousDate || localDateKey(previousDate) === localDateKey(date)) return null;
    return (
        <div className="my-3 flex items-center gap-3 text-[10px] text-muted-foreground/70">
            <span className="h-px flex-1 bg-border/50" />
            <time dateTime={localDateKey(date)}>{date.toLocaleDateString(locale, { dateStyle: 'long' })}</time>
            <span className="h-px flex-1 bg-border/50" />
        </div>
    );
}
