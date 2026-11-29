import { useState } from 'react';
import { ChevronDown, RotateCcw } from 'lucide-react';
import { useI18n } from '@/hooks';
import { cn } from '@/lib/utils';

/**
 * Stands in for a startup-recovery injection (src/lib/recoveryMessage.ts):
 * the same pill as CompactionDivider, never the injected text.
 */
export function RecoveryDivider() {
    const { t } = useI18n();
    const [expanded, setExpanded] = useState(false);
    return (
        <div className="flex flex-col items-center py-4 px-4">
            <button
                type="button"
                onClick={() => setExpanded(v => !v)}
                className="flex items-center gap-3 px-4 py-2 rounded-full bg-muted/50 border border-border/50 text-xs text-muted-foreground transition-colors cursor-pointer hover:bg-muted/80 hover:text-foreground/80"
            >
                <span className="flex items-center gap-1.5">
                    <RotateCcw className="size-3 text-primary" />
                    <span>{t('chat.recovery.chip')}</span>
                </span>
                <ChevronDown className={cn('size-3 transition-transform', expanded && 'rotate-180')} />
            </button>
            {expanded && (
                <div className="mt-2 max-w-2xl rounded-lg border border-border/50 bg-muted/20 px-4 py-3 text-xs text-muted-foreground">{t('chat.recovery.detail')}</div>
            )}
        </div>
    );
}
