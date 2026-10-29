import { useI18n } from '@/hooks/useI18n';

/**
 * A time as short as a chat list says it: "now", "4m", "3h" today, the
 * weekday within a week, the date before that.
 */
export function useShortTime(): (time: number, now: number) => string {
    const { t, getCurrentLanguage } = useI18n();
    const lang = getCurrentLanguage();
    return (time, now) => {
        const ago = Math.max(0, now - time);
        const today = new Date(now);
        today.setHours(0, 0, 0, 0);
        if (time >= today.getTime()) {
            if (ago < 60_000) return t('herdr.time.now');
            if (ago < 3_600_000) return t('herdr.time.minutes', { count: Math.floor(ago / 60_000) });
            return t('herdr.time.hours', { count: Math.floor(ago / 3_600_000) });
        }
        const options: Intl.DateTimeFormatOptions = ago < 6 * 86_400_000 ? { weekday: 'short' } : { month: 'short', day: 'numeric' };
        return new Intl.DateTimeFormat(lang, options).format(time);
    };
}
