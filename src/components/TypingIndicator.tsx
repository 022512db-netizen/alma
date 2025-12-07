import { cn } from '@/lib/utils';
import { useI18n } from '@/hooks';
import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/ui/tooltip';
import type { ToolAnalysisStage } from '@/types/chat';

interface TypingIndicatorProps {
    className?: string;
    toolAnalysisStage?: ToolAnalysisStage | null;
    toolAnalysisMessage?: string | null;
    selectedTools?: string[];
}

export function TypingIndicator({ className, toolAnalysisStage, toolAnalysisMessage, selectedTools }: TypingIndicatorProps) {
    const { t } = useI18n();

    // Determine what message to show
    let displayMessage: string;
    if (toolAnalysisStage && toolAnalysisMessage) {
        displayMessage = toolAnalysisMessage;
    } else {
        displayMessage = t('chat.aiThinking');
    }

    // Show selected tools count when ready
    const showToolsCount = toolAnalysisStage === 'ready' && selectedTools && selectedTools.length > 0;

    return (
        <div className={cn('flex items-start justify-start', className)}>
            <div className="flex flex-col gap-1 max-w-[80%] px-4 py-4">
                <div
                    className="flex items-center gap-2 fleeting highlight"
                    style={{
                        animationDuration: '1.6s',
                    }}
                >
                    <span className="text-sm text-muted-foreground">
                        {displayMessage}
                        {showToolsCount && (
                            <Tooltip>
                                <TooltipTrigger asChild>
                                    <span className="ml-1 text-violet-500 cursor-help underline decoration-dotted underline-offset-2">
                                        ({t('chat.tools.selectedCount', { count: selectedTools.length })})
                                    </span>
                                </TooltipTrigger>
                                <TooltipContent side="top" className="max-w-xs">
                                    <div className="text-xs">
                                        <p className="font-medium mb-1">{t('chat.tools.autoSelectedTools')}</p>
                                        <ul className="list-disc list-inside space-y-0.5">
                                            {selectedTools.map(tool => (
                                                <li key={tool}>{t(`chat.tools.items.${tool}.label`, tool)}</li>
                                            ))}
                                        </ul>
                                    </div>
                                </TooltipContent>
                            </Tooltip>
                        )}
                    </span>
                </div>
            </div>
        </div>
    );
}
