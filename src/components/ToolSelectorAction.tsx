import { useCallback, useMemo, useState, useRef, useEffect, memo } from 'react';
import {
    CheckSquareIcon,
    SquareMinusIcon,
    WrenchIcon,
    SparklesIcon,
    FolderOpenIcon,
    TerminalIcon,
    GlobeIcon,
    ListTodoIcon,
    LayoutGridIcon,
    LayoutListIcon,
    FileSearchIcon,
    FileTextIcon,
    FileEditIcon,
    FilePenIcon,
    FileCodeIcon,
    SearchIcon,
    SquareTerminalIcon,
    ScrollTextIcon,
    XCircleIcon,
    ListChecksIcon,
    ClipboardListIcon,
    PlayCircleIcon,
    StopCircleIcon,
    ZapIcon,
    SlashIcon,
    ServerIcon,
    PlugIcon,
    CheckCircle,
    AlertCircle,
    Loader2,
    Settings,
    RefreshCw,
    ChevronRightIcon,
    type LucideIcon,
} from 'lucide-react';
import { motion, LayoutGroup, AnimatePresence } from 'framer-motion';

import { Action } from '@/components/ai-elements/actions';
import { Tools3DIcon } from '@/components/icons/PromptBarIcons';
import { Button } from '@/components/ui/button';
import { Checkbox } from '@/components/ui/checkbox';
import { Switch } from '@/components/ui/switch';
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover';
import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/ui/tooltip';
import { Badge } from '@/components/ui/badge';
import {
    TOOL_GROUPS,
    ALL_TOOL_KEYS,
    sortToolKeys,
    AUTO_TOOL_SELECTION,
    type ToolKey,
    type ToolGroupId,
    type ExtendedToolSelectionMode,
} from '@/constants/tools';
import { useI18n, useMCPClientTools, useMCPServers, useMCPClientStatus } from '@/hooks';
import { cn } from '@/lib/utils';
import type { MCPInstalledServer } from '@/types/mcp';

/** Map group IDs to their corresponding icons */
const GROUP_ICON_MAP: Record<ToolGroupId, LucideIcon> = {
    workspace: FolderOpenIcon,
    shell: TerminalIcon,
    web: GlobeIcon,
    planning: ListTodoIcon,
};

/** Map tool keys to their corresponding icons */
const TOOL_ICON_MAP: Record<ToolKey, LucideIcon> = {
    // Workspace tools
    Glob: FileSearchIcon,
    Grep: SearchIcon,
    Read: FileTextIcon,
    Edit: FileEditIcon,
    Write: FilePenIcon,
    NotebookEdit: FileCodeIcon,
    // Shell tools
    Bash: SquareTerminalIcon,
    BashOutput: ScrollTextIcon,
    KillShell: XCircleIcon,
    // Web tools
    WebFetch: GlobeIcon,
    WebSearch: SearchIcon,
    // Planning tools
    Task: ListChecksIcon,
    TodoWrite: ClipboardListIcon,
    EnterPlanMode: PlayCircleIcon,
    ExitPlanMode: StopCircleIcon,
    Skill: ZapIcon,
    SlashCommand: SlashIcon,
    ToolSearch: WrenchIcon,
};

type ToolSelectorActionProps = {
    selectedTools: ExtendedToolSelectionMode;
    onChange: (next: ExtendedToolSelectionMode) => void;
    disabled?: boolean;
    // MCP server selection (merged from MCPSelectorAction)
    selectedMCPServers: string[];
    onMCPServersChange: (serverIds: string[]) => void;
    // Callback for hover card open/close state changes
    onOpenChange?: (open: boolean) => void;
    // Compact view preference (per-thread persistence)
    isCompactView?: boolean;
    onCompactViewChange?: (value: boolean) => void;
};

export const ToolSelectorAction = memo(function ToolSelectorAction({
    selectedTools,
    onChange,
    disabled,
    selectedMCPServers,
    onMCPServersChange,
    onOpenChange,
    isCompactView: isCompactViewProp,
    onCompactViewChange,
}: ToolSelectorActionProps) {
    const { t } = useI18n();
    // Use prop if provided, otherwise use local state for backwards compatibility
    const [localCompactView, setLocalCompactView] = useState(false);
    const isCompactView = isCompactViewProp ?? localCompactView;
    const setIsCompactView = onCompactViewChange ?? setLocalCompactView;
    const [isRefreshingMCP, setIsRefreshingMCP] = useState(false);
    const [isMCPSectionOpen, setIsMCPSectionOpen] = useState(false);
    const [isOpen, setIsOpen] = useState(false);
    const closeTimeoutRef = useRef<number | null>(null);
    const triggerRef = useRef<HTMLDivElement>(null);
    const contentRef = useRef<HTMLDivElement>(null);

    // Clear timeout on unmount
    useEffect(() => {
        return () => {
            if (closeTimeoutRef.current) {
                clearTimeout(closeTimeoutRef.current);
            }
        };
    }, []);

    // Handle open state changes and notify parent
    const handleOpenChange = useCallback(
        (open: boolean) => {
            setIsOpen(open);
            onOpenChange?.(open);
        },
        [onOpenChange]
    );

    // Handle mouse enter on trigger or content
    const handleMouseEnter = useCallback(() => {
        if (closeTimeoutRef.current) {
            clearTimeout(closeTimeoutRef.current);
            closeTimeoutRef.current = null;
        }
        handleOpenChange(true);
    }, [handleOpenChange]);

    // Handle mouse leave from trigger or content with delay
    const handleMouseLeave = useCallback(() => {
        if (closeTimeoutRef.current) {
            clearTimeout(closeTimeoutRef.current);
        }
        closeTimeoutRef.current = window.setTimeout(() => {
            handleOpenChange(false);
        }, 150); // Small delay to allow moving between trigger and content
    }, [handleOpenChange]);
    const { mcpTools: allMcpTools, mutate: mutateMCPTools } = useMCPClientTools();
    const { mcpServers, isLoading: isMCPLoading, mutate: mutateMCPServers } = useMCPServers();
    const { refresh: refreshMCPClient } = useMCPClientStatus();

    // Get enabled MCP servers
    const enabledMCPServers = useMemo(() => mcpServers.filter(s => s.enabled), [mcpServers]);
    const hasMCPServers = enabledMCPServers.length > 0;

    // Filter MCP tools to only show tools from selected servers
    const mcpTools = useMemo(() => {
        if (selectedMCPServers.length === 0) {
            return [];
        }
        return allMcpTools.filter(tool => selectedMCPServers.includes(tool.serverName));
    }, [allMcpTools, selectedMCPServers]);

    const isAutoMode = selectedTools === AUTO_TOOL_SELECTION;
    const toolsArray = useMemo(() => (isAutoMode ? [] : selectedTools), [isAutoMode, selectedTools]);
    const selectedToolCount = isAutoMode ? -1 : toolsArray.length;
    const selectedMCPCount = selectedMCPServers.length;

    // Group MCP tools by server
    const mcpToolsByServer = useMemo(() => {
        const grouped: Record<string, typeof mcpTools> = {};
        for (const tool of mcpTools) {
            if (!grouped[tool.serverName]) {
                grouped[tool.serverName] = [];
            }
            grouped[tool.serverName].push(tool);
        }
        return grouped;
    }, [mcpTools]);

    const handleToggle = useCallback(
        (tool: ToolKey | string, value: boolean) => {
            if (isAutoMode) {
                // Switching from auto to manual mode with this tool
                onChange(value ? [tool] : []);
                return;
            }
            if (value && toolsArray.includes(tool)) {
                return;
            }
            if (!value && !toolsArray.includes(tool)) {
                return;
            }
            // Sort built-in tools, but keep MCP tools at the end
            const builtInKeys = toolsArray.filter((k): k is ToolKey => !k.includes('__') && ALL_TOOL_KEYS.includes(k as ToolKey));
            const mcpKeys = toolsArray.filter(k => k.includes('__'));
            if (value) {
                if (tool.includes('__')) {
                    mcpKeys.push(tool);
                } else {
                    builtInKeys.push(tool as ToolKey);
                }
            } else {
                const idx = tool.includes('__') ? mcpKeys.indexOf(tool) : builtInKeys.indexOf(tool as ToolKey);
                if (idx !== -1) {
                    if (tool.includes('__')) {
                        mcpKeys.splice(idx, 1);
                    } else {
                        builtInKeys.splice(idx, 1);
                    }
                }
            }
            const next = [...sortToolKeys(builtInKeys), ...mcpKeys];
            onChange(next);
        },
        [onChange, toolsArray, isAutoMode]
    );

    const handleSelectAll = useCallback(() => {
        // Include both built-in and MCP tools
        const allMcpToolIds = mcpTools.map(t => t.id);
        onChange([...ALL_TOOL_KEYS, ...allMcpToolIds]);
    }, [onChange, mcpTools]);

    const handleClearAll = useCallback(() => {
        if (!isAutoMode && toolsArray.length === 0) return;
        onChange([]);
    }, [onChange, toolsArray, isAutoMode]);

    const handleAutoMode = useCallback(() => {
        onChange(AUTO_TOOL_SELECTION);
    }, [onChange]);

    // MCP server toggle handler
    const handleMCPServerToggle = useCallback(
        (serverId: string, checked: boolean) => {
            if (checked) {
                if (!selectedMCPServers.includes(serverId)) {
                    onMCPServersChange([...selectedMCPServers, serverId]);
                    // Refresh tools if we don't have tools for this server yet
                    const hasToolsForServer = allMcpTools.some(tool => tool.serverName === serverId);
                    if (!hasToolsForServer) {
                        mutateMCPTools();
                    }
                }
            } else {
                onMCPServersChange(selectedMCPServers.filter(id => id !== serverId));
            }
        },
        [selectedMCPServers, onMCPServersChange, allMcpTools, mutateMCPTools]
    );

    const handleSelectAllMCPServers = useCallback(() => {
        onMCPServersChange(enabledMCPServers.map(s => s.id));
        // Refresh tools if we might be missing some
        if (allMcpTools.length === 0) {
            mutateMCPTools();
        }
    }, [enabledMCPServers, onMCPServersChange, allMcpTools.length, mutateMCPTools]);

    const handleClearAllMCPServers = useCallback(() => {
        onMCPServersChange([]);
    }, [onMCPServersChange]);

    const getMCPStatusIcon = (server: MCPInstalledServer) => {
        switch (server.status) {
            case 'connected':
                return <CheckCircle size={12} className="text-emerald-600/70" />;
            case 'connecting':
                return <Loader2 size={12} className="animate-spin text-muted-foreground" />;
            case 'error':
                return <AlertCircle size={12} className="text-red-500" />;
            default:
                return <ServerIcon size={12} className="text-muted-foreground" />;
        }
    };

    const handleOpenMCPSettings = useCallback(() => {
        if (window.settingsWindow) {
            window.settingsWindow.open('mcp').catch(console.error);
        }
    }, []);

    const handleRefreshMCP = useCallback(async () => {
        setIsRefreshingMCP(true);
        try {
            await refreshMCPClient();
            await mutateMCPServers();
            await mutateMCPTools(); // Also refresh tools list after reconnecting
        } finally {
            setIsRefreshingMCP(false);
        }
    }, [refreshMCPClient, mutateMCPServers, mutateMCPTools]);

    const handleSelectGroup = useCallback(
        (groupKeys: (ToolKey | string)[]) => {
            if (isAutoMode) {
                // Switch from auto to manual with this group
                const builtIn = groupKeys.filter((k): k is ToolKey => !k.includes('__'));
                const mcp = groupKeys.filter(k => k.includes('__'));
                onChange([...sortToolKeys(builtIn), ...mcp]);
                return;
            }
            const existing = new Set(toolsArray);
            let changed = false;
            for (const key of groupKeys) {
                if (!existing.has(key)) {
                    existing.add(key);
                    changed = true;
                }
            }
            if (!changed) return;
            const builtIn = Array.from(existing).filter((k): k is ToolKey => !k.includes('__') && ALL_TOOL_KEYS.includes(k as ToolKey));
            const mcp = Array.from(existing).filter(k => k.includes('__'));
            onChange([...sortToolKeys(builtIn), ...mcp]);
        },
        [onChange, toolsArray, isAutoMode]
    );

    const handleClearGroup = useCallback(
        (groupKeys: (ToolKey | string)[]) => {
            if (isAutoMode) return;
            const groupSet = new Set(groupKeys);
            const next = toolsArray.filter(key => !groupSet.has(key));
            if (next.length === toolsArray.length) return;
            onChange(next);
        },
        [onChange, toolsArray, isAutoMode]
    );

    return (
        <Popover open={isOpen} onOpenChange={handleOpenChange}>
            <PopoverTrigger asChild>
                <div ref={triggerRef} onMouseEnter={handleMouseEnter} onMouseLeave={handleMouseLeave}>
                    <Action
                        label={t('chat.tools.button')}
                        disabled={disabled}
                        className={cn(
                            isAutoMode || selectedToolCount > 0 || selectedMCPCount > 0
                                ? 'bg-primary/10 text-primary hover:text-primary focus-visible:text-primary'
                                : 'text-muted-foreground'
                        )}
                    >
                        <Tools3DIcon className="size-4" />
                        {isAutoMode ? (
                            <span className="absolute -top-0.5 -right-0.5 rounded-full bg-primary/80 text-primary-foreground text-[7px] leading-none min-w-3 h-3 flex items-center justify-center font-medium">
                                A
                            </span>
                        ) : (
                            (selectedToolCount > 0 || selectedMCPCount > 0) && (
                                <span className="absolute -top-0.5 -right-0.5 rounded-full bg-primary/80 text-primary-foreground text-[8px] leading-none min-w-3 h-3 flex items-center justify-center">
                                    {selectedToolCount + selectedMCPCount}
                                </span>
                            )
                        )}
                    </Action>
                </div>
            </PopoverTrigger>
            <PopoverContent
                ref={contentRef}
                className="flex w-80 max-h-[var(--radix-popover-content-available-height)] flex-col overflow-hidden p-0"
                sideOffset={10}
                align="start"
                collisionPadding={16}
                avoidCollisions
                onMouseEnter={handleMouseEnter}
                onMouseLeave={handleMouseLeave}
            >
                <div className="shrink-0 border-b px-4 py-3">
                    <div className="flex items-center justify-between">
                        <p className="text-sm font-medium leading-tight text-foreground">{t('chat.tools.button')}</p>
                        <Button
                            size="icon"
                            variant="ghost"
                            type="button"
                            className="size-7"
                            onClick={() => setIsCompactView(!isCompactView)}
                            aria-label={t('chat.tools.switchLayout')}
                        >
                            {isCompactView ? <LayoutListIcon className="size-4" /> : <LayoutGridIcon className="size-4" />}
                        </Button>
                    </div>
                    <p className="mt-1 text-xs text-muted-foreground leading-snug">{t('chat.tools.description')}</p>
                    <div className="mt-2 flex flex-wrap gap-2">
                        <Button size="sm" variant={isAutoMode ? 'default' : 'outline'} type="button" onClick={handleAutoMode}>
                            <SparklesIcon className="size-3.5 mr-1" />
                            {t('chat.tools.auto')}
                        </Button>
                        <Button size="sm" variant="secondary" type="button" onClick={handleSelectAll}>
                            {t('chat.tools.selectAll')}
                        </Button>
                        <Button size="sm" variant="ghost" type="button" onClick={handleClearAll}>
                            {t('chat.tools.clearAll')}
                        </Button>
                    </div>
                    {isAutoMode && <p className="mt-2 text-xs text-primary leading-snug">{t('chat.tools.autoDescription')}</p>}
                </div>
                <LayoutGroup>
                    <div className="relative flex min-h-0 flex-1 flex-col">
                        <motion.div
                            layout
                            className={cn('min-h-0 max-h-[260px] flex-1 overflow-y-auto', isCompactView ? 'p-3' : 'pr-2 py-2')}
                            transition={{ layout: { duration: 0.3, ease: [0.4, 0, 0.2, 1] } }}
                        >
                            {TOOL_GROUPS.map(group => {
                                const groupKeys = group.tools.map(tool => tool.key);
                                const groupAllSelected = !isAutoMode && groupKeys.every(key => toolsArray.includes(key));
                                const groupHasSelection = !isAutoMode && groupKeys.some(key => toolsArray.includes(key));
                                const iconLabel = groupAllSelected ? t('chat.tools.clearGroup') : t('chat.tools.selectGroup');
                                const IconComponent = groupAllSelected ? SquareMinusIcon : CheckSquareIcon;
                                const handleGroupIconClick = () => {
                                    if (groupAllSelected && groupHasSelection) {
                                        handleClearGroup(groupKeys);
                                        return;
                                    }
                                    handleSelectGroup(groupKeys);
                                };
                                const GroupIcon = GROUP_ICON_MAP[group.id];

                                return (
                                    <motion.div
                                        key={group.id}
                                        layout
                                        className={cn(isCompactView ? 'mb-3 last:mb-0' : 'px-4 py-2')}
                                        transition={{ duration: 0.3, ease: [0.4, 0, 0.2, 1] }}
                                    >
                                        {/* Group header */}
                                        <motion.div
                                            layout
                                            className="flex items-center justify-between gap-2"
                                            transition={{ duration: 0.3, ease: [0.4, 0, 0.2, 1] }}
                                        >
                                            <motion.div layout className="flex items-center gap-1.5">
                                                <GroupIcon className={cn('text-muted-foreground', isCompactView ? 'size-3' : 'size-3.5')} />
                                                <p
                                                    className={cn(
                                                        'font-semibold uppercase tracking-wide text-muted-foreground',
                                                        isCompactView ? 'text-[10px]' : 'text-xs'
                                                    )}
                                                >
                                                    {t(group.labelKey)}
                                                </p>
                                            </motion.div>
                                            <Tooltip>
                                                <TooltipTrigger asChild>
                                                    <button
                                                        type="button"
                                                        className={cn(
                                                            'rounded-md text-muted-foreground transition-colors hover:text-foreground hover:bg-primary/10',
                                                            isCompactView
                                                                ? 'size-5 flex items-center justify-center'
                                                                : 'size-7 flex items-center justify-center'
                                                        )}
                                                        aria-label={iconLabel}
                                                        disabled={disabled}
                                                        onClick={handleGroupIconClick}
                                                    >
                                                        <IconComponent className={isCompactView ? 'size-3' : 'size-4'} />
                                                    </button>
                                                </TooltipTrigger>
                                                <TooltipContent side="bottom">
                                                    <p>{iconLabel}</p>
                                                </TooltipContent>
                                            </Tooltip>
                                        </motion.div>

                                        {/* Tools container */}
                                        <motion.div
                                            layout
                                            className={cn(isCompactView ? 'flex flex-wrap gap-2.5 mt-1.5' : 'mt-2 flex flex-col gap-2')}
                                            transition={{ duration: 0.3, ease: [0.4, 0, 0.2, 1] }}
                                        >
                                            {group.tools.map(tool => {
                                                const checked = !isAutoMode && toolsArray.includes(tool.key);
                                                const ToolIcon = TOOL_ICON_MAP[tool.key];
                                                const checkboxId = `tool-option-${tool.key}`;

                                                return (
                                                    <motion.div
                                                        key={tool.key}
                                                        layout="position"
                                                        className={cn(
                                                            'rounded-md',
                                                            isCompactView && 'transition-[background-color,color,box-shadow] duration-200',
                                                            isCompactView
                                                                ? cn(
                                                                      'flex items-center justify-center size-8',
                                                                      'hover:bg-primary/15 dark:hover:bg-primary/25',
                                                                      checked ? 'bg-primary/20 text-primary ring-1 ring-primary/30' : 'text-muted-foreground'
                                                                  )
                                                                : 'flex gap-3 -mx-2 px-2 py-1.5 hover:bg-primary/15 dark:hover:bg-primary/25'
                                                        )}
                                                        transition={{
                                                            layout: { duration: 0.3, ease: [0.4, 0, 0.2, 1] },
                                                        }}
                                                    >
                                                        {isCompactView ? (
                                                            <Tooltip>
                                                                <TooltipTrigger asChild>
                                                                    <div
                                                                        role="button"
                                                                        tabIndex={disabled ? -1 : 0}
                                                                        aria-disabled={disabled || undefined}
                                                                        onClick={disabled ? undefined : () => handleToggle(tool.key, !checked)}
                                                                        onKeyDown={
                                                                            disabled
                                                                                ? undefined
                                                                                : (e: React.KeyboardEvent) => {
                                                                                      if (e.key === 'Enter' || e.key === ' ') {
                                                                                          e.preventDefault();
                                                                                          handleToggle(tool.key, !checked);
                                                                                      }
                                                                                  }
                                                                        }
                                                                        className="flex items-center justify-center w-full h-full cursor-pointer"
                                                                    >
                                                                        <ToolIcon className="size-4" />
                                                                    </div>
                                                                </TooltipTrigger>
                                                                <TooltipContent side="bottom" className="max-w-48">
                                                                    <p className="font-medium">{t(tool.labelKey)}</p>
                                                                    <p className="text-xs text-muted-foreground">{t(tool.descriptionKey)}</p>
                                                                </TooltipContent>
                                                            </Tooltip>
                                                        ) : (
                                                            <>
                                                                <Checkbox
                                                                    id={checkboxId}
                                                                    checked={checked}
                                                                    onCheckedChange={value => handleToggle(tool.key, value === true)}
                                                                    disabled={disabled}
                                                                />
                                                                <label htmlFor={checkboxId} className="flex-1 cursor-pointer select-none">
                                                                    <span className="block text-sm font-medium leading-tight text-foreground">
                                                                        {t(tool.labelKey)}
                                                                    </span>
                                                                    <span className="block text-xs text-muted-foreground leading-snug">
                                                                        {t(tool.descriptionKey)}
                                                                    </span>
                                                                </label>
                                                            </>
                                                        )}
                                                    </motion.div>
                                                );
                                            })}
                                        </motion.div>
                                    </motion.div>
                                );
                            })}

                            {/* MCP Tools Section */}
                            {Object.keys(mcpToolsByServer).length > 0 && (
                                <>
                                    {Object.entries(mcpToolsByServer).map(([serverName, serverTools]) => {
                                        const serverToolIds = serverTools.map(t => t.id);
                                        const serverAllSelected = !isAutoMode && serverToolIds.every(id => toolsArray.includes(id));
                                        const serverHasSelection = !isAutoMode && serverToolIds.some(id => toolsArray.includes(id));
                                        const iconLabel = serverAllSelected ? t('chat.tools.clearGroup') : t('chat.tools.selectGroup');
                                        const IconComponent = serverAllSelected ? SquareMinusIcon : CheckSquareIcon;
                                        const handleServerIconClick = () => {
                                            if (serverAllSelected && serverHasSelection) {
                                                handleClearGroup(serverToolIds);
                                                return;
                                            }
                                            handleSelectGroup(serverToolIds);
                                        };

                                        return (
                                            <motion.div
                                                key={`mcp-${serverName}`}
                                                layout
                                                className={cn(isCompactView ? 'mb-3 last:mb-0' : 'px-4 py-2')}
                                                transition={{ duration: 0.3, ease: [0.4, 0, 0.2, 1] }}
                                            >
                                                {/* MCP Server header */}
                                                <motion.div
                                                    layout
                                                    className="flex items-center justify-between gap-2"
                                                    transition={{ duration: 0.3, ease: [0.4, 0, 0.2, 1] }}
                                                >
                                                    <motion.div layout className="flex items-center gap-1.5">
                                                        <ServerIcon className={cn('text-muted-foreground', isCompactView ? 'size-3' : 'size-3.5')} />
                                                        <p
                                                            className={cn(
                                                                'font-semibold uppercase tracking-wide text-muted-foreground',
                                                                isCompactView ? 'text-[10px]' : 'text-xs'
                                                            )}
                                                        >
                                                            {serverName}
                                                        </p>
                                                        <span className="text-[9px] px-1 py-0.5 rounded bg-primary/10 text-primary font-medium">MCP</span>
                                                    </motion.div>
                                                    <Tooltip>
                                                        <TooltipTrigger asChild>
                                                            <button
                                                                type="button"
                                                                className={cn(
                                                                    'rounded-md text-muted-foreground transition-colors hover:text-foreground hover:bg-primary/10',
                                                                    isCompactView
                                                                        ? 'size-5 flex items-center justify-center'
                                                                        : 'size-7 flex items-center justify-center'
                                                                )}
                                                                aria-label={iconLabel}
                                                                disabled={disabled}
                                                                onClick={handleServerIconClick}
                                                            >
                                                                <IconComponent className={isCompactView ? 'size-3' : 'size-4'} />
                                                            </button>
                                                        </TooltipTrigger>
                                                        <TooltipContent side="bottom">
                                                            <p>{iconLabel}</p>
                                                        </TooltipContent>
                                                    </Tooltip>
                                                </motion.div>

                                                {/* MCP Tools container */}
                                                <motion.div
                                                    layout
                                                    className={cn(isCompactView ? 'flex flex-wrap gap-2.5 mt-1.5' : 'mt-2 flex flex-col gap-2')}
                                                    transition={{ duration: 0.3, ease: [0.4, 0, 0.2, 1] }}
                                                >
                                                    {serverTools.map(mcpTool => {
                                                        const checked = !isAutoMode && toolsArray.includes(mcpTool.id);
                                                        const checkboxId = `tool-option-${mcpTool.id}`;

                                                        return (
                                                            <motion.div
                                                                key={mcpTool.id}
                                                                layout="position"
                                                                className={cn(
                                                                    'rounded-md',
                                                                    isCompactView && 'transition-[background-color,color,box-shadow] duration-200',
                                                                    isCompactView
                                                                        ? cn(
                                                                              'flex items-center justify-center size-8',
                                                                              'hover:bg-primary/15 dark:hover:bg-primary/25',
                                                                              checked
                                                                                  ? 'bg-primary/20 text-primary ring-1 ring-primary/30'
                                                                                  : 'text-muted-foreground'
                                                                          )
                                                                        : 'flex gap-3 -mx-2 px-2 py-1.5 hover:bg-primary/15 dark:hover:bg-primary/25'
                                                                )}
                                                                transition={{
                                                                    layout: { duration: 0.3, ease: [0.4, 0, 0.2, 1] },
                                                                }}
                                                            >
                                                                {isCompactView ? (
                                                                    <Tooltip>
                                                                        <TooltipTrigger asChild>
                                                                            <button
                                                                                type="button"
                                                                                disabled={disabled}
                                                                                onClick={() => handleToggle(mcpTool.id, !checked)}
                                                                                className="flex items-center justify-center w-full h-full"
                                                                            >
                                                                                <PlugIcon className="size-4" />
                                                                            </button>
                                                                        </TooltipTrigger>
                                                                        <TooltipContent side="bottom" className="max-w-48">
                                                                            <p className="font-medium">{mcpTool.name}</p>
                                                                            <p className="text-xs text-muted-foreground">{mcpTool.description || 'MCP tool'}</p>
                                                                        </TooltipContent>
                                                                    </Tooltip>
                                                                ) : (
                                                                    <>
                                                                        <Checkbox
                                                                            id={checkboxId}
                                                                            checked={checked}
                                                                            onCheckedChange={value => handleToggle(mcpTool.id, value === true)}
                                                                            disabled={disabled}
                                                                        />
                                                                        <label htmlFor={checkboxId} className="flex-1 cursor-pointer select-none">
                                                                            <span className="block text-sm font-medium leading-tight text-foreground">
                                                                                {mcpTool.name}
                                                                            </span>
                                                                            <span className="block text-xs text-muted-foreground leading-snug">
                                                                                {mcpTool.description || 'MCP tool'}
                                                                            </span>
                                                                        </label>
                                                                    </>
                                                                )}
                                                            </motion.div>
                                                        );
                                                    })}
                                                </motion.div>
                                            </motion.div>
                                        );
                                    })}
                                </>
                            )}
                        </motion.div>
                        {!isCompactView && (
                            <motion.div
                                initial={{ opacity: 0 }}
                                animate={{ opacity: 1 }}
                                transition={{ duration: 0.2, delay: 0.1 }}
                                className="pointer-events-none absolute bottom-0 left-0 right-0 h-8 bg-gradient-to-t from-popover to-transparent"
                            />
                        )}
                    </div>
                </LayoutGroup>

                {/* MCP Servers Section - Collapsible */}
                <div className="border-t border-border">
                    <button
                        type="button"
                        className="flex w-full items-center justify-between px-4 py-2.5 hover:bg-muted/50 transition-colors"
                        onClick={() => setIsMCPSectionOpen(!isMCPSectionOpen)}
                    >
                        <div className="flex items-center gap-1.5">
                            <ChevronRightIcon
                                className={cn('size-3.5 text-muted-foreground transition-transform duration-200', isMCPSectionOpen && 'rotate-90')}
                            />
                            <PlugIcon className="size-3.5 text-muted-foreground" />
                            <span className="text-sm font-medium text-foreground">{t('chat.mcp.title')}</span>
                            {selectedMCPCount > 0 && (
                                <span className="ml-1 rounded-full bg-primary/20 text-primary text-[10px] min-w-4 h-4 flex items-center justify-center font-medium">
                                    {selectedMCPCount}
                                </span>
                            )}
                        </div>
                        <div className="flex items-center gap-1" onClick={e => e.stopPropagation()}>
                            <Tooltip>
                                <TooltipTrigger asChild>
                                    <Button
                                        size="icon"
                                        variant="ghost"
                                        type="button"
                                        className="size-6"
                                        onClick={handleRefreshMCP}
                                        disabled={isRefreshingMCP}
                                        aria-label={t('chat.mcp.refresh')}
                                    >
                                        <RefreshCw className={cn('size-3.5', isRefreshingMCP && 'animate-spin')} />
                                    </Button>
                                </TooltipTrigger>
                                <TooltipContent side="bottom">
                                    <p>{t('chat.mcp.refresh')}</p>
                                </TooltipContent>
                            </Tooltip>
                            <Tooltip>
                                <TooltipTrigger asChild>
                                    <Button
                                        size="icon"
                                        variant="ghost"
                                        type="button"
                                        className="size-6"
                                        onClick={handleOpenMCPSettings}
                                        aria-label={t('chat.mcp.openSettings')}
                                    >
                                        <Settings className="size-3.5" />
                                    </Button>
                                </TooltipTrigger>
                                <TooltipContent side="bottom">
                                    <p>{t('chat.mcp.openSettings')}</p>
                                </TooltipContent>
                            </Tooltip>
                        </div>
                    </button>
                    <AnimatePresence initial={false}>
                        {isMCPSectionOpen && (
                            <motion.div
                                initial={{ height: 0, opacity: 0 }}
                                animate={{ height: 'auto', opacity: 1 }}
                                exit={{ height: 0, opacity: 0 }}
                                transition={{ duration: 0.25, ease: [0.33, 1, 0.68, 1] }}
                                className="overflow-hidden"
                            >
                                <div className="px-4 py-3">
                                    <p className="text-xs text-muted-foreground leading-snug mb-2">{t('chat.mcp.description')}</p>

                                    {isMCPLoading ? (
                                        <div className="flex items-center justify-center py-4">
                                            <Loader2 className="h-5 w-5 animate-spin text-muted-foreground" />
                                        </div>
                                    ) : !hasMCPServers ? (
                                        <div className="py-3 text-center">
                                            <ServerIcon className="mx-auto h-6 w-6 text-muted-foreground/50 mb-2" />
                                            <p className="text-xs text-muted-foreground mb-2">{t('chat.mcp.noServers')}</p>
                                            <Button size="sm" variant="outline" className="h-7 text-xs" onClick={handleOpenMCPSettings}>
                                                {t('chat.mcp.installServers')}
                                            </Button>
                                        </div>
                                    ) : (
                                        <>
                                            <div className="flex flex-wrap gap-2 mb-2">
                                                <Button
                                                    size="sm"
                                                    variant="secondary"
                                                    type="button"
                                                    className="h-6 text-xs"
                                                    onClick={handleSelectAllMCPServers}
                                                    disabled={disabled}
                                                >
                                                    {t('chat.mcp.selectAll')}
                                                </Button>
                                                <Button
                                                    size="sm"
                                                    variant="ghost"
                                                    type="button"
                                                    className="h-6 text-xs"
                                                    onClick={handleClearAllMCPServers}
                                                    disabled={disabled}
                                                >
                                                    {t('chat.mcp.clearAll')}
                                                </Button>
                                            </div>
                                            <div className="space-y-1 max-h-[120px] overflow-y-auto">
                                                {enabledMCPServers.map(server => {
                                                    const isSelected = selectedMCPServers.includes(server.id);
                                                    return (
                                                        <div
                                                            key={server.id}
                                                            className={cn(
                                                                'flex items-center gap-2.5 px-2 py-1.5 rounded-md transition-colors',
                                                                'hover:bg-primary/10',
                                                                isSelected && 'bg-primary/5'
                                                            )}
                                                        >
                                                            <Switch
                                                                checked={isSelected}
                                                                onCheckedChange={checked => handleMCPServerToggle(server.id, checked)}
                                                                disabled={disabled}
                                                                className="scale-75 data-[state=checked]:bg-primary"
                                                            />
                                                            <div className="flex-1 min-w-0">
                                                                <div className="flex items-center gap-1.5">
                                                                    {getMCPStatusIcon(server)}
                                                                    <span className="text-xs font-medium truncate">{server.name}</span>
                                                                </div>
                                                            </div>
                                                            {server.status === 'error' && server.lastError && (
                                                                <Badge variant="destructive" className="text-[9px] px-1 py-0">
                                                                    {t('chat.mcp.error')}
                                                                </Badge>
                                                            )}
                                                        </div>
                                                    );
                                                })}
                                            </div>
                                        </>
                                    )}
                                </div>
                            </motion.div>
                        )}
                    </AnimatePresence>
                </div>
            </PopoverContent>
        </Popover>
    );
});
