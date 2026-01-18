import { memo } from 'react';
import { AlertCircleIcon, CheckCircle2Icon } from 'lucide-react';
import { cn } from '@/lib/utils';
import { useI18n } from '@/hooks';

export interface LiveCodingConsoleProps {
    error: Error | null;
    isPlaying: boolean;
}

export const LiveCodingConsole = memo(function LiveCodingConsole({ error, isPlaying }: LiveCodingConsoleProps) {
    const { t } = useI18n();

    if (!error && !isPlaying) {
        return null;
    }

    return (
        <div
            className={cn(
                'flex items-center gap-2 px-4 py-2 text-xs border-t',
                error ? 'bg-destructive/10 text-destructive' : 'bg-accent/10 text-accent-foreground'
            )}
        >
            {error ? (
                <>
                    <AlertCircleIcon className="h-4 w-4 shrink-0" />
                    <span className="truncate font-mono">{error.message}</span>
                </>
            ) : isPlaying ? (
                <>
                    <CheckCircle2Icon className="h-4 w-4 shrink-0 text-accent" />
                    <span className="text-muted-foreground">{t('liveCoding.playing', 'Playing...')}</span>
                </>
            ) : null}
        </div>
    );
});

export default LiveCodingConsole;
