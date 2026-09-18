'use client';

import { useControllableState } from '@radix-ui/react-use-controllable-state';
import { Collapsible, CollapsibleContent, CollapsibleTrigger } from '@/components/ui/collapsible';
import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/ui/tooltip';
import { cn } from '@/lib/utils';
import { BrainIcon, ChevronDownIcon, WrenchIcon, Wand2Icon } from 'lucide-react';
import type { ComponentProps } from 'react';
import { createContext, memo, useContext, useEffect, useMemo, useRef, useState } from 'react';
import { useSettings } from '@/hooks/useSettings';
import { useTranslation } from 'react-i18next';
import { useSidebarContext } from '@/contexts/useSidebarContext';
import { resolveSkillNames } from '@/lib/skillNames';
import { useSkills } from '@/hooks';
import { Response } from './response';

export interface MemoryInfo {
    id: string;
    content: string;
}

type ReasoningContextValue = {
    isStreaming: boolean;
    isOpen: boolean;
    setIsOpen: (open: boolean) => void;
    duration: number;
    autoSelectedTools?: string[];
    autoSelectedSkills?: string[];
    /** Persisted alongside message.metadata.autoSelectedSkills, index-aligned to those ids. */
    autoSelectedSkillNames?: string[];
    memories?: MemoryInfo[];
};

const ReasoningContext = createContext<ReasoningContextValue | null>(null);

const useReasoning = () => {
    const context = useContext(ReasoningContext);
    if (!context) {
        throw new Error('Reasoning components must be used within Reasoning');
    }
    return context;
};

export type ReasoningProps = ComponentProps<typeof Collapsible> & {
    isStreaming?: boolean;
    open?: boolean;
    defaultOpen?: boolean;
    onOpenChange?: (open: boolean) => void;
    duration?: number;
    autoSelectedTools?: string[];
    autoSelectedSkills?: string[];
    autoSelectedSkillNames?: string[];
    memories?: MemoryInfo[];
};

const AUTO_CLOSE_DELAY = 1000;

export const Reasoning = memo(
    ({
        className,
        isStreaming = false,
        open,
        defaultOpen = false,
        onOpenChange,
        duration: durationProp,
        autoSelectedTools,
        autoSelectedSkills,
        autoSelectedSkillNames,
        memories,
        children,
        ...props
    }: ReasoningProps) => {
        const { settings } = useSettings();
        const autoCollapseReasoning = settings?.chat?.autoCollapseReasoning ?? false;

        const [isOpen, setIsOpen] = useControllableState({
            prop: open,
            defaultProp: defaultOpen,
            onChange: onOpenChange,
        });
        const [duration, setDuration] = useControllableState({
            prop: durationProp,
            defaultProp: 0,
        });

        const [startTime, setStartTime] = useState<number | null>(null);
        const wasStreamingRef = useRef(isStreaming);

        // Track duration when streaming starts and ends
        useEffect(() => {
            if (isStreaming) {
                if (startTime === null) {
                    setStartTime(Date.now());
                }
            } else if (startTime !== null) {
                const newDuration = Math.round((Date.now() - startTime) / 1000);
                setDuration(newDuration);
                setStartTime(null);
            }
        }, [isStreaming, startTime, setDuration]);

        // Auto-open while streaming (only if autoCollapseReasoning is false)
        useEffect(() => {
            if (isStreaming && !isOpen && !autoCollapseReasoning) {
                setIsOpen(true);
            }
        }, [isStreaming, isOpen, setIsOpen, autoCollapseReasoning]);

        // Auto-close shortly after a streaming session finishes (once per session)
        useEffect(() => {
            const wasStreaming = wasStreamingRef.current;
            wasStreamingRef.current = isStreaming;

            if (!isStreaming && wasStreaming && isOpen && !defaultOpen) {
                const timer = setTimeout(() => {
                    setIsOpen(false);
                }, AUTO_CLOSE_DELAY);

                return () => clearTimeout(timer);
            }

            return undefined;
        }, [isStreaming, isOpen, defaultOpen, setIsOpen]);

        const handleOpenChange = (newOpen: boolean) => {
            setIsOpen(newOpen);
        };

        // Memoized: Reasoning re-renders on every delta flush while thinking
        // streams; an inline value object forced React to walk the whole
        // reasoning subtree for context consumers on each of those renders.
        const contextValue = useMemo(
            () => ({ isStreaming, isOpen, setIsOpen, duration, autoSelectedTools, autoSelectedSkills, autoSelectedSkillNames, memories }),
            [isStreaming, isOpen, setIsOpen, duration, autoSelectedTools, autoSelectedSkills, autoSelectedSkillNames, memories]
        );

        return (
            <ReasoningContext.Provider value={contextValue}>
                <Collapsible className={cn('not-prose', className)} onOpenChange={handleOpenChange} open={isOpen} {...props}>
                    {children}
                </Collapsible>
            </ReasoningContext.Provider>
        );
    }
);

export type ReasoningTriggerProps = ComponentProps<typeof CollapsibleTrigger> & {
    title?: string;
};

export const ReasoningTrigger = memo(({ className, children, ...props }: ReasoningTriggerProps) => {
    const { isStreaming, isOpen, duration, autoSelectedTools, autoSelectedSkills, autoSelectedSkillNames: persistedSkillNames, memories } = useReasoning();
    const { t } = useTranslation();
    const { collapsed: sidebarCollapsed, width: sidebarWidth } = useSidebarContext();
    const { enabledSkills } = useSkills();

    const showAutoTools = Boolean(autoSelectedTools && autoSelectedTools.length > 0);
    const showAutoSkills = Boolean(autoSelectedSkills && autoSelectedSkills.length > 0);
    const showMemories = Boolean(memories && memories.length > 0);

    // Resolve skill IDs to names
    const autoSelectedSkillNames = resolveSkillNames(autoSelectedSkills || [], enabledSkills, autoSelectedSkills, persistedSkillNames);

    return (
        <CollapsibleTrigger
            className={cn(
                'group flex flex-wrap items-center gap-x-2 gap-y-1 py-2 text-muted-foreground/70 text-sm transition-colors duration-150 hover:text-muted-foreground',
                className
            )}
            {...props}
        >
            {children ?? (
                <>
                    <BrainIcon className="size-4" />
                    {isStreaming ? (
                        <p className="shimmer-text shimmer-text-active whitespace-nowrap">{t('reasoning.thinking')}</p>
                    ) : duration > 0 ? (
                        <p className="whitespace-nowrap">{t('reasoning.duration', { duration })}</p>
                    ) : (
                        <p className="whitespace-nowrap">{t('reasoning.thought')}</p>
                    )}
                    <ChevronDownIcon className={cn('size-4 transition-transform', isOpen ? 'rotate-180' : 'rotate-0')} />
                    {showMemories && memories && (
                        <Tooltip>
                            <TooltipTrigger asChild>
                                <span
                                    className={cn(
                                        'ml-2 inline-flex shrink-0 items-center gap-1 whitespace-nowrap text-muted-foreground/70 cursor-help transition-colors hover:text-muted-foreground',
                                        isStreaming && 'result-settle-in'
                                    )}
                                    onClick={e => e.stopPropagation()}
                                >
                                    <BrainIcon className="size-3" />
                                    {t('chat.memory.retrievedCount', { count: memories.length })}
                                </span>
                            </TooltipTrigger>
                            <TooltipContent
                                side="top"
                                className="max-w-sm"
                                collisionPadding={{ left: sidebarCollapsed ? 10 : sidebarWidth + 20, right: 10, top: 10, bottom: 10 }}
                            >
                                <div className="text-xs">
                                    <p className="font-medium mb-1">{t('chat.memory.retrievedMemories')}</p>
                                    <ul className="space-y-1.5">
                                        {memories.map(memory => (
                                            <li key={memory.id} className="text-muted-foreground line-clamp-2">
                                                {memory.content}
                                            </li>
                                        ))}
                                    </ul>
                                </div>
                            </TooltipContent>
                        </Tooltip>
                    )}
                    {showAutoTools && autoSelectedTools && (
                        <Tooltip>
                            <TooltipTrigger asChild>
                                <span
                                    className={cn(
                                        'ml-2 inline-flex shrink-0 items-center gap-1 whitespace-nowrap text-muted-foreground/70 cursor-help transition-colors hover:text-muted-foreground',
                                        isStreaming && 'result-settle-in'
                                    )}
                                    onClick={e => e.stopPropagation()}
                                >
                                    <WrenchIcon className="size-3" />
                                    {t('chat.tools.selectedCount', { count: autoSelectedTools.length })}
                                </span>
                            </TooltipTrigger>
                            <TooltipContent side="top" className="max-w-xs">
                                <div className="text-xs">
                                    <p className="font-medium mb-1">{t('chat.tools.autoSelectedTools')}</p>
                                    <ul className="list-disc list-inside space-y-0.5 max-h-60 overflow-y-auto">
                                        {autoSelectedTools.map(tool => (
                                            <li key={tool}>{t(`chat.tools.items.${tool}.label`, tool)}</li>
                                        ))}
                                    </ul>
                                </div>
                            </TooltipContent>
                        </Tooltip>
                    )}
                    {showAutoSkills && autoSelectedSkills && (
                        <Tooltip>
                            <TooltipTrigger asChild>
                                <span
                                    className={cn(
                                        'ml-2 inline-flex shrink-0 items-center gap-1 whitespace-nowrap text-muted-foreground/70 cursor-help transition-colors hover:text-muted-foreground',
                                        isStreaming && 'result-settle-in'
                                    )}
                                    onClick={e => e.stopPropagation()}
                                >
                                    <Wand2Icon className="size-3" />
                                    {t('chat.skills.selectedCount', { count: autoSelectedSkills.length })}
                                </span>
                            </TooltipTrigger>
                            <TooltipContent side="top" className="max-w-xs">
                                <div className="text-xs">
                                    <p className="font-medium mb-1">{t('chat.skills.autoSelectedSkills')}</p>
                                    <ul className="list-disc list-inside space-y-0.5">
                                        {autoSelectedSkillNames.map(name => (
                                            <li key={name}>{name}</li>
                                        ))}
                                    </ul>
                                </div>
                            </TooltipContent>
                        </Tooltip>
                    )}
                </>
            )}
        </CollapsibleTrigger>
    );
});

export type ReasoningContentProps = ComponentProps<typeof CollapsibleContent> & {
    children: React.ReactNode;
    /** If true, render children directly without wrapping in Response component */
    rawContent?: boolean;
};

export const ReasoningContent = memo(({ className, children, rawContent, ...props }: ReasoningContentProps) => (
    <CollapsibleContent
        className={cn(
            'mt-4 text-sm',
            'data-[state=closed]:fade-out-0 data-[state=closed]:slide-out-to-top-2 data-[state=open]:slide-in-from-top-2 text-popover-foreground outline-none data-[state=closed]:animate-out data-[state=open]:animate-in',
            className
        )}
        {...props}
    >
        {rawContent ? <div className="grid gap-2">{children}</div> : <Response className="grid gap-2">{children as string}</Response>}
    </CollapsibleContent>
));

Reasoning.displayName = 'Reasoning';
ReasoningTrigger.displayName = 'ReasoningTrigger';
ReasoningContent.displayName = 'ReasoningContent';
