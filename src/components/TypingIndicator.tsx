import { useState, useEffect } from 'react';
import { cn } from '@/lib/utils';
import { useI18n, useSkills } from '@/hooks';
import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/ui/tooltip';
import { Brain, Wrench, Wand2, Sparkles } from 'lucide-react';
import type { ToolAnalysisStage, SkillAnalysisStage, MemoryRetrievalStage, RetrievedMemory } from '@/types/chat';

// Duration to show conclusive messages before reverting to "Thinking..."
const CONCLUSIVE_MESSAGE_DURATION = 2000; // 2 seconds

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
    selectedTools,
    skillAnalysisStage,
    skillAnalysisMessage,
    selectedSkills,
    memoryRetrievalStage,
    memoryRetrievalMessage,
    retrievedMemories,
    isCompacting,
    compactionInfo,
}: TypingIndicatorProps) {
    const { t } = useI18n();
    const { enabledSkills } = useSkills();

    // Track whether to show conclusive messages or revert to "Thinking..."
    const [hideConclusiveToolMessage, setHideConclusiveToolMessage] = useState(false);
    const [hideConclusiveSkillMessage, setHideConclusiveSkillMessage] = useState(false);

    // Check if current analysis messages are conclusive (ready stage)
    const isConclusiveToolMessage = toolAnalysisStage === 'ready';
    const isConclusiveSkillMessage = skillAnalysisStage === 'ready';

    // When tool analysis reaches 'ready' stage, start timer to hide conclusive message
    useEffect(() => {
        if (isConclusiveToolMessage) {
            setHideConclusiveToolMessage(false);
            const timer = setTimeout(() => {
                setHideConclusiveToolMessage(true);
            }, CONCLUSIVE_MESSAGE_DURATION);
            return () => clearTimeout(timer);
        } else {
            setHideConclusiveToolMessage(false);
        }
    }, [isConclusiveToolMessage, toolAnalysisMessage]);

    // When skill analysis reaches 'ready' stage, start timer to hide conclusive message
    useEffect(() => {
        if (isConclusiveSkillMessage) {
            setHideConclusiveSkillMessage(false);
            const timer = setTimeout(() => {
                setHideConclusiveSkillMessage(true);
            }, CONCLUSIVE_MESSAGE_DURATION);
            return () => clearTimeout(timer);
        } else {
            setHideConclusiveSkillMessage(false);
        }
    }, [isConclusiveSkillMessage, skillAnalysisMessage]);

    // Determine what message to show - prioritize compaction, then memory, then skill, then tool
    let displayMessage: string;
    if (isCompacting) {
        displayMessage = t('chat.autoCompact.compacting');
    } else if (compactionInfo) {
        // Show compaction result message when we have compactionInfo but not actively compacting
        displayMessage = t('chat.autoCompact.compactedTitle');
    } else if (memoryRetrievalStage === 'retrieving' && memoryRetrievalMessage) {
        displayMessage = t('chat.memory.retrieving');
    } else if (skillAnalysisStage && skillAnalysisMessage && !(isConclusiveSkillMessage && hideConclusiveSkillMessage)) {
        displayMessage = skillAnalysisMessage;
    } else if (toolAnalysisStage && toolAnalysisMessage && !(isConclusiveToolMessage && hideConclusiveToolMessage)) {
        displayMessage = toolAnalysisMessage;
    } else {
        displayMessage = t('chat.aiThinking');
    }

    // Show selected tools count when we have selected tools
    const showToolsCount = selectedTools && selectedTools.length > 0;

    // Show selected skills count when we have selected skills
    const showSkillsCount = selectedSkills && selectedSkills.length > 0;

    // Get skill names from IDs
    const selectedSkillNames =
        selectedSkills?.map(id => {
            const skill = enabledSkills.find(s => s.id === id);
            return skill?.name || id;
        }) || [];

    // Show retrieved memories count when we have memories
    const showMemoriesCount = retrievedMemories && retrievedMemories.length > 0;

    return (
        <div className={cn('flex items-start justify-start', className)}>
            <div className="flex flex-col gap-1 max-w-[80%] px-4 py-4">
                <div className="flex items-center gap-2">
                    <span className="text-sm text-muted-foreground flex items-center gap-2 whitespace-nowrap overflow-hidden">
                        <span
                            className="fleeting highlight truncate"
                            style={{
                                animationDuration: '1.6s',
                            }}
                        >
                            {displayMessage}
                        </span>
                        {showMemoriesCount && (
                            <Tooltip>
                                <TooltipTrigger asChild>
                                    <span className="inline-flex shrink-0 items-center gap-1 text-muted-foreground/70 cursor-help transition-colors hover:text-muted-foreground">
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
                                    <span className="inline-flex shrink-0 items-center gap-1 text-muted-foreground/70 cursor-help transition-colors hover:text-muted-foreground">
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
                        {showSkillsCount && (
                            <Tooltip>
                                <TooltipTrigger asChild>
                                    <span className="inline-flex shrink-0 items-center gap-1 text-muted-foreground/70 cursor-help transition-colors hover:text-muted-foreground">
                                        <Wand2 className="size-3" />
                                        {t('chat.skills.selectedCount', { count: selectedSkills!.length })}
                                    </span>
                                </TooltipTrigger>
                                <TooltipContent side="top" className="max-w-xs">
                                    <div className="text-xs">
                                        <p className="font-medium mb-1">{t('chat.skills.autoSelectedSkills')}</p>
                                        <ul className="list-disc list-inside space-y-0.5">
                                            {selectedSkillNames.map(name => (
                                                <li key={name}>{name}</li>
                                            ))}
                                        </ul>
                                    </div>
                                </TooltipContent>
                            </Tooltip>
                        )}
                        {compactionInfo && (
                            <Tooltip>
                                <TooltipTrigger asChild>
                                    <span className="inline-flex shrink-0 items-center gap-1 text-muted-foreground/70 cursor-help transition-colors hover:text-muted-foreground">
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
