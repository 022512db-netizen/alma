import { useState, useRef, useEffect, useCallback, memo } from 'react';
import { SlidersHorizontal, LayoutGridIcon, LayoutListIcon, SearchIcon } from 'lucide-react';

import { Action } from '@/components/ai-elements/actions';
import { Button } from '@/components/ui/button';
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover';
import { ToolSelectorPanel } from '@/components/ToolSelectorAction';
import { AUTO_SKILL_SELECTION, SkillSelectorPanel, type SkillSelectionMode } from '@/components/SkillSelectorAction';
import { AUTO_TOOL_SELECTION, type ExtendedToolSelectionMode } from '@/constants/tools';
import { useI18n } from '@/hooks';
import { cn } from '@/lib/utils';

type CapabilitiesTab = 'tools' | 'skills';

type CapabilitiesActionProps = {
    selectedTools: ExtendedToolSelectionMode;
    onToolsChange: (next: ExtendedToolSelectionMode) => void;
    selectedMCPServers: string[];
    onMCPServersChange: (serverIds: string[]) => void;
    toolsCompactView?: boolean;
    onToolsCompactViewChange?: (value: boolean) => void;
    selectedSkillIds: SkillSelectionMode;
    onSkillsChange: (skillIds: SkillSelectionMode) => void;
    disabled?: boolean;
};

/**
 * Single composer entry point for run capabilities: one quiet trigger, one
 * popover, with Tools and Skills as flat tabs inside. Replaces the two
 * separate toolbar actions so the resting row stays short.
 */
export const CapabilitiesAction = memo(function CapabilitiesAction({
    selectedTools,
    onToolsChange,
    selectedMCPServers,
    onMCPServersChange,
    toolsCompactView,
    onToolsCompactViewChange,
    selectedSkillIds,
    onSkillsChange,
    disabled,
}: CapabilitiesActionProps) {
    const { t } = useI18n();
    const [isOpen, setIsOpen] = useState(false);
    const [tab, setTab] = useState<CapabilitiesTab>('tools');
    const [query, setQuery] = useState('');
    const closeTimeoutRef = useRef<number | null>(null);

    useEffect(() => {
        if (!isOpen) setQuery('');
    }, [isOpen]);

    useEffect(() => {
        return () => {
            if (closeTimeoutRef.current) {
                clearTimeout(closeTimeoutRef.current);
            }
        };
    }, []);

    const handleMouseEnter = useCallback(() => {
        if (closeTimeoutRef.current) {
            clearTimeout(closeTimeoutRef.current);
            closeTimeoutRef.current = null;
        }
        setIsOpen(true);
    }, []);

    const handleMouseLeave = useCallback(() => {
        if (closeTimeoutRef.current) {
            clearTimeout(closeTimeoutRef.current);
        }
        closeTimeoutRef.current = window.setTimeout(() => {
            setIsOpen(false);
        }, 150); // Small delay to allow moving between trigger and content
    }, []);

    const toolsAuto = selectedTools === AUTO_TOOL_SELECTION;
    const skillsAuto = selectedSkillIds === AUTO_SKILL_SELECTION;
    const toolCount = toolsAuto ? 0 : selectedTools.length + selectedMCPServers.length;
    const skillCount = skillsAuto ? 0 : selectedSkillIds.length;
    const totalCount = toolCount + skillCount;

    const tabs: { key: CapabilitiesTab; label: string; count: number }[] = [
        { key: 'tools', label: t('chat.tools.button'), count: toolCount },
        { key: 'skills', label: t('chat.skills.title'), count: skillCount },
    ];

    return (
        <Popover open={isOpen} onOpenChange={setIsOpen}>
            <PopoverTrigger asChild>
                <div onMouseEnter={handleMouseEnter} onMouseLeave={handleMouseLeave}>
                    <Action
                        label={t('chat.capabilities.button')}
                        disabled={disabled}
                        className={cn('composer-action', totalCount > 0 ? 'text-foreground/85' : 'text-muted-foreground')}
                    >
                        <SlidersHorizontal className="size-4" />
                        {totalCount > 0 && <span className="text-[11px] font-medium leading-none tabular-nums">{totalCount}</span>}
                    </Action>
                </div>
            </PopoverTrigger>
            <PopoverContent
                // Fixed height (not max-h): this popover opens upward, and Radix only
                // repositions after a content resize, so a tab switch that changes the
                // height shows a mispositioned frame ("re-pop" flash). Constant outer
                // geometry means the popper never needs to move.
                className="flex h-[min(560px,var(--radix-popover-content-available-height))] w-80 flex-col overflow-hidden p-0"
                sideOffset={10}
                align="start"
                collisionPadding={16}
                avoidCollisions
                onOpenAutoFocus={e => e.preventDefault()}
                onMouseEnter={handleMouseEnter}
                onMouseLeave={handleMouseLeave}
            >
                {tab === 'tools' ? (
                    <ToolSelectorPanel
                        embedded
                        selectedTools={selectedTools}
                        onChange={onToolsChange}
                        disabled={disabled}
                        selectedMCPServers={selectedMCPServers}
                        onMCPServersChange={onMCPServersChange}
                        isCompactView={toolsCompactView}
                        onCompactViewChange={onToolsCompactViewChange}
                        filterQuery={query}
                    />
                ) : (
                    <SkillSelectorPanel embedded selectedSkillIds={selectedSkillIds} onChange={onSkillsChange} disabled={disabled} filterQuery={query} />
                )}
                <div className="relative shrink-0 border-t px-3 py-2">
                    <SearchIcon className="pointer-events-none absolute left-5 top-1/2 size-3.5 -translate-y-1/2 text-muted-foreground" />
                    <input
                        type="text"
                        value={query}
                        onChange={e => setQuery(e.target.value)}
                        placeholder={t('chat.capabilities.searchPlaceholder')}
                        className="h-7 w-full rounded-md border border-input bg-transparent pl-7 pr-2 text-sm outline-none placeholder:text-muted-foreground focus-visible:ring-1 focus-visible:ring-ring"
                    />
                </div>
                {/* The popover opens upward from the composer, so its bottom edge is
                    the stable one — the tab strip lives there. At the top, a tab switch
                    that shrinks the content would drop the strip out from under the
                    cursor and the hover-close timer would dismiss the whole popover. */}
                <div className="flex shrink-0 items-center gap-1 border-t px-2">
                    {tabs.map(({ key, label, count }) => (
                        <button
                            key={key}
                            type="button"
                            onClick={() => setTab(key)}
                            className={cn(
                                'relative px-2.5 pb-2.5 pt-2 text-sm font-medium transition-colors',
                                tab === key ? 'text-foreground' : 'text-muted-foreground hover:text-foreground'
                            )}
                        >
                            {label}
                            {count > 0 && <span className="ml-1 text-[11px] text-muted-foreground tabular-nums">{count}</span>}
                            {tab === key && <span className="absolute inset-x-2.5 -top-px h-0.5 rounded-full bg-foreground" />}
                        </button>
                    ))}
                    {tab === 'tools' && onToolsCompactViewChange && (
                        <Button
                            size="icon"
                            variant="ghost"
                            type="button"
                            className="ml-auto mr-0.5 size-7"
                            onClick={() => onToolsCompactViewChange(!toolsCompactView)}
                            aria-label={t('chat.tools.switchLayout')}
                        >
                            {toolsCompactView ? <LayoutListIcon className="size-4" /> : <LayoutGridIcon className="size-4" />}
                        </Button>
                    )}
                </div>
            </PopoverContent>
        </Popover>
    );
});
