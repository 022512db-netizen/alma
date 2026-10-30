import { useMemo, memo, useCallback, useState } from 'react';
import { Wand2, User, FolderGit2, Terminal, Store, Package } from 'lucide-react';

import { Action } from '@/components/ai-elements/actions';
import { Checkbox } from '@/components/ui/checkbox';
import { HoverCard, HoverCardContent, HoverCardTrigger } from '@/components/ui/hover-card';
import { Badge } from '@/components/ui/badge';
import { useI18n, useSkills } from '@/hooks';
import { cn } from '@/lib/utils';
import type { Skill } from '@/types/skill';

export const AUTO_SKILL_SELECTION = '__auto_skill__' as const;
export type SkillSelectionMode = string[] | typeof AUTO_SKILL_SELECTION;

type SkillSelectorActionProps = {
    selectedSkillIds: SkillSelectionMode;
    onChange: (skillIds: SkillSelectionMode) => void;
    disabled?: boolean;
};

export type SkillSelectorPanelProps = {
    selectedSkillIds: SkillSelectionMode;
    onChange: (skillIds: SkillSelectionMode) => void;
    disabled?: boolean;
    /** Rendered inside a shared container (the combined Tools & Skills popover): skip the title row. */
    embedded?: boolean;
    /** Live filter from the shared popover's search field. */
    filterQuery?: string;
};

/** The skill-selection panel body, shared by the standalone action trigger and the combined Tools & Skills popover. */
export const SkillSelectorPanel = memo(function SkillSelectorPanel({
    selectedSkillIds,
    onChange,
    disabled,
    embedded = false,
    filterQuery,
}: SkillSelectorPanelProps) {
    const { t } = useI18n();
    const { enabledSkills: allEnabledSkills } = useSkills();
    const query = (filterQuery ?? '').trim().toLowerCase();
    const enabledSkills = useMemo(
        () => (query ? allEnabledSkills.filter(s => `${s.name} ${s.description || ''}`.toLowerCase().includes(query)) : allEnabledSkills),
        [allEnabledSkills, query]
    );

    const isAutoMode = selectedSkillIds === AUTO_SKILL_SELECTION;
    const selectedIdsArray = isAutoMode ? [] : selectedSkillIds;

    const handleToggleSkill = useCallback(
        (skillId: string, checked: boolean) => {
            // When toggling a skill, switch from auto mode to manual mode
            const currentIds = isAutoMode ? [] : selectedSkillIds;
            if (checked) {
                onChange([...currentIds, skillId]);
            } else {
                onChange(currentIds.filter(id => id !== skillId));
            }
        },
        [onChange, selectedSkillIds, isAutoMode]
    );

    const handleSelectAll = useCallback(() => {
        onChange(allEnabledSkills.map(s => s.id));
    }, [onChange, allEnabledSkills]);

    const handleClearAll = useCallback(() => {
        onChange([]);
    }, [onChange]);

    const handleAutoMode = useCallback(() => {
        onChange(AUTO_SKILL_SELECTION);
    }, [onChange]);

    // Group skills by source
    const groupedSkills = useMemo(() => {
        const bundled = enabledSkills.filter(s => s.source === 'bundled');
        const personal = enabledSkills.filter(s => s.source === 'personal');
        const claudeCode = enabledSkills.filter(s => s.source === 'claude-code');
        const codex = enabledSkills.filter(s => s.source === 'codex');
        const agents = enabledSkills.filter(s => s.source === 'agents');
        const marketplace = enabledSkills.filter(s => s.source === 'marketplace');
        const project = enabledSkills.filter(s => s.source === 'project');
        return { bundled, personal, claudeCode, codex, agents, marketplace, project };
    }, [enabledSkills]);

    const renderSkillItem = (skill: Skill) => {
        const isSelected = selectedIdsArray.includes(skill.id);

        return (
            <div
                key={skill.id}
                className="flex items-start gap-2 py-1.5 px-2 rounded hover:bg-muted/50 cursor-pointer"
                onClick={() => handleToggleSkill(skill.id, !isSelected)}
            >
                <Checkbox checked={isSelected} className="mt-0.5" disabled={disabled} />
                <div className="flex-1 min-w-0">
                    <div className="flex items-center gap-1.5">
                        <span className="text-sm font-medium truncate">{skill.name}</span>
                        {skill.license && skill.license.length <= 15 && (
                            <Badge variant="outline" className="text-[10px] px-1 py-0 h-4">
                                {skill.license}
                            </Badge>
                        )}
                    </div>
                    <p className="text-xs text-muted-foreground line-clamp-2">{skill.description}</p>
                </div>
            </div>
        );
    };

    return (
        <>
            <div className="shrink-0 p-3 border-b">
                <div className={cn('flex items-center', embedded ? 'justify-start' : 'justify-between')}>
                    {!embedded && (
                        <div className="flex items-center gap-2">
                            <Wand2 size={16} className="text-muted-foreground" />
                            <span className="font-medium text-sm">{t('chat.skills.title')}</span>
                        </div>
                    )}
                    <div className="flex items-center gap-1">
                        <button
                            className={cn(
                                'text-xs px-1.5 py-0.5 rounded hover:bg-muted',
                                isAutoMode ? 'text-primary font-medium' : 'text-muted-foreground hover:text-foreground'
                            )}
                            onClick={handleAutoMode}
                            disabled={disabled}
                        >
                            {t('chat.skills.auto')}
                        </button>
                        <span className="text-muted-foreground/50">|</span>
                        <button
                            className="text-xs text-muted-foreground hover:text-foreground px-1.5 py-0.5 rounded hover:bg-muted"
                            onClick={handleSelectAll}
                            disabled={disabled}
                        >
                            {t('chat.skills.selectAll')}
                        </button>
                        <span className="text-muted-foreground/50">|</span>
                        <button
                            className="text-xs text-muted-foreground hover:text-foreground px-1.5 py-0.5 rounded hover:bg-muted"
                            onClick={handleClearAll}
                            disabled={disabled}
                        >
                            {t('chat.skills.clearAll')}
                        </button>
                    </div>
                </div>
                {isAutoMode && (
                    <p className="text-xs text-muted-foreground mt-2 flex items-center gap-1">
                        <Wand2 size={10} />
                        {t('chat.skills.autoDesc')}
                    </p>
                )}
            </div>

            <div className="min-h-0 flex-1 overflow-y-auto p-2">
                {/* Bundled Skills */}
                {groupedSkills.bundled.length > 0 && (
                    <div key="group-bundled" className="mb-2">
                        <div className="flex items-center gap-1.5 px-2 py-1 text-xs font-medium text-muted-foreground">
                            <Package size={12} />
                            <span>{t('chat.skills.bundled', 'Built-in')}</span>
                        </div>
                        {groupedSkills.bundled.map(renderSkillItem)}
                    </div>
                )}

                {/* Personal Skills */}
                {groupedSkills.personal.length > 0 && (
                    <div key="group-personal" className="mb-2">
                        <div className="flex items-center gap-1.5 px-2 py-1 text-xs font-medium text-muted-foreground">
                            <User size={12} />
                            <span>{t('chat.skills.personal')}</span>
                        </div>
                        {groupedSkills.personal.map(renderSkillItem)}
                    </div>
                )}

                {/* Claude Code Skills */}
                {groupedSkills.claudeCode.length > 0 && (
                    <div key="group-claudeCode" className="mb-2">
                        <div className="flex items-center gap-1.5 px-2 py-1 text-xs font-medium text-muted-foreground">
                            <Terminal size={12} />
                            <span>{t('chat.skills.claudeCode')}</span>
                        </div>
                        {groupedSkills.claudeCode.map(renderSkillItem)}
                    </div>
                )}

                {/* Codex CLI Skills */}
                {groupedSkills.codex.length > 0 && (
                    <div key="group-codex" className="mb-2">
                        <div className="flex items-center gap-1.5 px-2 py-1 text-xs font-medium text-muted-foreground">
                            <Terminal size={12} />
                            <span>{t('chat.skills.codex', 'Codex CLI')}</span>
                        </div>
                        {groupedSkills.codex.map(renderSkillItem)}
                    </div>
                )}

                {/* Agent Skills (skills.sh) */}
                {groupedSkills.agents.length > 0 && (
                    <div key="group-agents" className="mb-2">
                        <div className="flex items-center gap-1.5 px-2 py-1 text-xs font-medium text-muted-foreground">
                            <Terminal size={12} />
                            <span>{t('chat.skills.agents', 'Agent Skills')}</span>
                        </div>
                        {groupedSkills.agents.map(renderSkillItem)}
                    </div>
                )}

                {/* Marketplace Skills */}
                {groupedSkills.marketplace.length > 0 && (
                    <div key="group-marketplace" className="mb-2">
                        <div className="flex items-center gap-1.5 px-2 py-1 text-xs font-medium text-muted-foreground">
                            <Store size={12} />
                            <span>{t('chat.skills.marketplace')}</span>
                        </div>
                        {groupedSkills.marketplace.map(renderSkillItem)}
                    </div>
                )}

                {/* Project Skills */}
                {groupedSkills.project.length > 0 && (
                    <div key="group-project">
                        <div className="flex items-center gap-1.5 px-2 py-1 text-xs font-medium text-muted-foreground">
                            <FolderGit2 size={12} />
                            <span>{t('chat.skills.project')}</span>
                        </div>
                        {groupedSkills.project.map(renderSkillItem)}
                    </div>
                )}

                {enabledSkills.length === 0 && (
                    <div key="empty-state" className="py-4 text-center text-sm text-muted-foreground">
                        {t('chat.skills.noSkills')}
                    </div>
                )}
            </div>
        </>
    );
});

export const SkillSelectorAction = memo(function SkillSelectorAction({ selectedSkillIds, onChange, disabled }: SkillSelectorActionProps) {
    const { isLoading } = useSkills();
    const [isOpen, setIsOpen] = useState(false);

    const isAutoMode = selectedSkillIds === AUTO_SKILL_SELECTION;
    const selectedCount = isAutoMode ? 0 : selectedSkillIds.length;

    return (
        <HoverCard open={isOpen} onOpenChange={setIsOpen} openDelay={80} closeDelay={120}>
            <HoverCardTrigger asChild>
                <div>
                    <Action
                        disabled={disabled || isLoading}
                        className={cn('composer-action', !isAutoMode && selectedCount > 0 ? 'text-foreground/85' : 'text-muted-foreground')}
                    >
                        <Wand2 className="size-4" />
                        {!isAutoMode && selectedCount > 0 && <span className="text-[11px] font-medium leading-none tabular-nums">{selectedCount}</span>}
                    </Action>
                </div>
            </HoverCardTrigger>

            <HoverCardContent
                side="top"
                align="start"
                sideOffset={8}
                collisionPadding={16}
                avoidCollisions
                className="flex w-72 max-h-[var(--radix-hover-card-content-available-height)] flex-col overflow-hidden p-0"
            >
                <SkillSelectorPanel selectedSkillIds={selectedSkillIds} onChange={onChange} disabled={disabled} />
            </HoverCardContent>
        </HoverCard>
    );
});
