import { useState, useEffect } from 'react';
import { cn } from '@/lib/utils';
import { useI18n } from '@/hooks';
import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/ui/tooltip';
import { Brain, Wrench, Sparkles } from 'lucide-react';
import type { ToolAnalysisStage, MemoryRetrievalStage, RetrievedMemory } from '@/types/chat';

// Duration to show conclusive messages before reverting to "Thinking..."
const CONCLUSIVE_MESSAGE_DURATION = 2000; // 2 seconds

interface TypingIndicatorProps {
    className?: string;
    toolAnalysisStage?: ToolAnalysisStage | null;
    toolAnalysisMessage?: string | null;
    selectedTools?: string[];
    memoryRetrievalStage?: MemoryRetrievalStage | null;
    memoryRetrievalMessage?: string | null;
    retrievedMemories?: RetrievedMemory[];
    isCompacting?: boolean;
    compactionInfo?: { compactedCount: number; savedTokens: number } | null;
}

export function TypingIndicator({
    className,
    toolAnalysisStage,
    toolAnalysisMessage,
    selectedTools,
    memoryRetrievalStage,
    memoryRetrievalMessage,
    retrievedMemories,
    isCompacting,
    compactionInfo,
}: TypingIndicatorProps) {
    const { t } = useI18n();

    // Track whether to show conclusive messages or revert to "Thinking..."
    const [hideConclusiveMessage, setHideConclusiveMessage] = useState(false);

    // Check if current tool analysis message is conclusive (ready stage)
    const isConclusiveToolMessage = toolAnalysisStage === 'ready';

    // When tool analysis reaches 'ready' stage, start timer to hide conclusive message
    useEffect(() => {
        if (isConclusiveToolMessage) {
            setHideConclusiveMessage(false); // Reset when new conclusive message arrives
            const timer = setTimeout(() => {
                setHideConclusiveMessage(true);
            }, CONCLUSIVE_MESSAGE_DURATION);
            return () => clearTimeout(timer);
        } else {
            setHideConclusiveMessage(false); // Reset when not in ready stage
        }
    }, [isConclusiveToolMessage, toolAnalysisMessage]);

    // Determine what message to show - prioritize compaction, then memory retrieval
    let displayMessage: string;
    if (isCompacting) {
        displayMessage = t('chat.autoCompact.compacting');
    } else if (memoryRetrievalStage === 'retrieving' && memoryRetrievalMessage) {
        displayMessage = t('chat.memory.retrieving');
    } else if (toolAnalysisStage && toolAnalysisMessage && !(isConclusiveToolMessage && hideConclusiveMessage)) {
        displayMessage = toolAnalysisMessage;
    } else {
        displayMessage = t('chat.aiThinking');
    }

    // Show selected tools count when we have selected tools
    const showToolsCount = selectedTools && selectedTools.length > 0;

    // Show retrieved memories count when we have memories
    const showMemoriesCount = retrievedMemories && retrievedMemories.length > 0;

    return (
        <div className={cn('flex items-start justify-start', className)}>
            <div className="flex flex-col gap-1 max-w-[80%] px-4 py-4">
                <div className="flex items-center gap-2">
                    <span className="text-sm text-muted-foreground flex items-center gap-2">
                        <span
                            className="fleeting highlight"
                            style={{
                                animationDuration: '1.6s',
                            }}
                        >
                            {displayMessage}
                        </span>
                        {showMemoriesCount && (
                            <Tooltip>
                                <TooltipTrigger asChild>
                                    <span className="inline-flex items-center gap-1 text-primary cursor-help underline decoration-dotted underline-offset-2">
                                        <Brain className="size-3" />
                                        {t('chat.memory.retrievedCount', { count: retrievedMemories!.length })}
                                    </span>
                                </TooltipTrigger>
                                <TooltipContent side="top" className="max-w-sm">
                                    <div className="text-xs">
                                        <p className="font-medium mb-1">{t('chat.memory.retrievedMemories')}</p>
                                        <ul className="space-y-1.5">
                                            {retrievedMemories!.map(memory => (
                                                <li key={memory.id} className="text-muted-foreground line-clamp-2">
                                                    {memory.content}
                                                </li>
                                            ))}
                                        </ul>
                                    </div>
                                </TooltipContent>
                            </Tooltip>
                        )}
                        {showToolsCount && (
                            <Tooltip>
                                <TooltipTrigger asChild>
                                    <span className="inline-flex items-center gap-1 text-primary cursor-help underline decoration-dotted underline-offset-2">
                                        <Wrench className="size-3" />
                                        {t('chat.tools.selectedCount', { count: selectedTools.length })}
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
                        {compactionInfo && (
                            <Tooltip>
                                <TooltipTrigger asChild>
                                    <span className="inline-flex items-center gap-1 text-primary cursor-help underline decoration-dotted underline-offset-2">
                                        <Sparkles className="size-3" />
                                        {t('chat.autoCompact.compacted', { count: compactionInfo.compactedCount })}
                                    </span>
                                </TooltipTrigger>
                                <TooltipContent side="top" className="max-w-xs">
                                    <div className="text-xs">
                                        <p className="font-medium mb-1">{t('chat.autoCompact.compactedTitle')}</p>
                                        <p className="text-muted-foreground">
                                            {t('chat.autoCompact.savedTokens', { tokens: compactionInfo.savedTokens.toLocaleString() })}
                                        </p>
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
