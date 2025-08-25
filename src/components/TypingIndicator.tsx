import { cn } from '@/lib/utils';
import { useI18n } from '@/hooks';

interface TypingIndicatorProps {
    className?: string;
}

export function TypingIndicator({ className }: TypingIndicatorProps) {
    const { t } = useI18n();

    return (
        <div className={cn('flex items-start justify-start', className)}>
            <div className="flex flex-col gap-1 max-w-[80%] px-4 py-4">
                <div
                    className="flex items-center gap-2 bg-muted/30 fleeting highlight"
                    style={{
                        animationDuration: '1.6s',
                    }}
                >
                    <span className="text-sm text-muted-foreground">{t('chat.aiThinking')}</span>
                </div>
            </div>
        </div>
    );
}
