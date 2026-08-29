import { cn } from '@/lib/utils';
import { useI18n } from '@/hooks';
import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/ui/tooltip';
import { FoldVertical } from 'lucide-react';
import { LoadingOrb, type LoadingKind } from '@/components/ui/loading-orb';
import type { ToolAnalysisStage, SkillAnalysisStage, MemoryRetrievalStage, RetrievedMemory } from '@/types/chat';

interface TypingIndicatorProps {
    className?: string;
    toolAnalysisStage?: ToolAnalysisStage | null;
    toolAnalysisMessage?: string | null;
    selectedTools?: string[];
    skillAnalysisStage?: SkillAnalysisStage | null;
    skillAnalysisMessage?: string | null;
    selectedSkills?: string[];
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
    skillAnalysisStage,
    skillAnalysisMessage,
    memoryRetrievalStage,
    memoryRetrievalMessage,
    isCompacting,
    compactionInfo,
}: TypingIndicatorProps) {
    const { t } = useI18n();

    // Conclusive (ready-stage) analysis messages are never displayed — see below.
    const isConclusiveToolMessage = toolAnalysisStage === 'ready';
    const isConclusiveSkillMessage = skillAnalysisStage === 'ready';

    // Determine what message to show — progress states only. Conclusive
    // "Selected N skills" echoes are skipped entirely: generation starts right
    // after analysis lands, so they only ever flashed for a frame; the durable
    // record is the message's own memories/skills indicator row.
    //
    // The orb is chosen from the same branch as the text, so the animation and
    // the words can never describe different work.
    let displayMessage: string;
    let kind: LoadingKind;
    if (isCompacting) {
        displayMessage = t('chat.autoCompact.compacting');
        kind = 'compacting';
    } else if (compactionInfo) {
        // Show compaction result message when we have compactionInfo but not actively compacting
        displayMessage = t('chat.autoCompact.compactedTitle');
        kind = 'thinking';
    } else if (memoryRetrievalStage === 'retrieving' && memoryRetrievalMessage) {
        displayMessage = t('chat.memory.retrieving');
        kind = 'searchingMemory';
    } else if (skillAnalysisStage && skillAnalysisMessage && !isConclusiveSkillMessage) {
        displayMessage = skillAnalysisMessage;
        kind = 'choosingSkills';
    } else if (toolAnalysisStage && toolAnalysisMessage && !isConclusiveToolMessage) {
        displayMessage = toolAnalysisMessage;
        kind = 'choosingTools';
    } else {
        displayMessage = t('chat.aiThinking');
        kind = 'thinking';
    }

    // No count chips here at all: memories/tools/skills stats live on the
    // message's own persistent indicator row. Any transient echo in this
    // pre-generation line inevitably reads as a flash (analysis lasts only a
    // few hundred ms), so this indicator is pure progress text.

    return (
        <div className={cn('flex items-start justify-start', className)}>
            <div className="flex flex-col gap-1 max-w-[80%] px-4 pb-4">
                <div className="flex items-center gap-2">
                    <span className="text-sm text-muted-foreground flex items-center gap-2 whitespace-nowrap overflow-hidden">
                        {/* 16 rather than the 20 preset: this line is a quiet
                            pre-generation note, and at 20 the orb outweighed
                            the 14px text beside it. The canvas still renders
                            at 20, so the extra pixels sharpen it. */}
                        <LoadingOrb kind={kind} label={displayMessage} cssSize={16} />
                        <span className="shimmer-text shimmer-text-active truncate">{displayMessage}</span>
                        {compactionInfo && (
                            <Tooltip>
                                <TooltipTrigger asChild>
                                    <span className="inline-flex shrink-0 items-center gap-1 text-muted-foreground/70 cursor-help transition-colors hover:text-muted-foreground">
                                        <FoldVertical className="size-3" />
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
