import { useCallback, useMemo, useState } from 'react';
import { Plug, Server, CheckCircle, AlertCircle, Loader2, Settings, RefreshCw } from 'lucide-react';

import { Action } from '@/components/ai-elements/actions';
import { Button } from '@/components/ui/button';
import { Switch } from '@/components/ui/switch';
import { HoverCard, HoverCardContent, HoverCardTrigger } from '@/components/ui/hover-card';
import { ScrollArea } from '@/components/ui/scroll-area';
import { Badge } from '@/components/ui/badge';
import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/ui/tooltip';
import { useMCPServers, useMCPClientStatus, useI18n } from '@/hooks';
import { cn } from '@/lib/utils';
import type { MCPInstalledServer } from '@/types/mcp';

declare global {
    interface Window {
        settings?: {
            openWindow: () => void;
        };
    }
}

type MCPSelectorActionProps = {
    selectedMCPServers: string[];
    onChange: (serverIds: string[]) => void;
    disabled?: boolean;
};

export function MCPSelectorAction({ selectedMCPServers, onChange, disabled }: MCPSelectorActionProps) {
    const { t } = useI18n();
    const { mcpServers, isLoading, mutate: mutateMCPServers } = useMCPServers();
    const { refresh: refreshMCPClient } = useMCPClientStatus();
    const [isRefreshing, setIsRefreshing] = useState(false);

    const enabledServers = useMemo(() => mcpServers.filter(s => s.enabled), [mcpServers]);
    const selectedCount = selectedMCPServers.length;
    const hasServers = enabledServers.length > 0;

    const handleToggle = useCallback(
        (serverId: string, checked: boolean) => {
            if (checked) {
                if (!selectedMCPServers.includes(serverId)) {
                    onChange([...selectedMCPServers, serverId]);
                }
            } else {
                onChange(selectedMCPServers.filter(id => id !== serverId));
            }
        },
        [selectedMCPServers, onChange]
    );

    const handleSelectAll = useCallback(() => {
        onChange(enabledServers.map(s => s.id));
    }, [enabledServers, onChange]);

    const handleClearAll = useCallback(() => {
        onChange([]);
    }, [onChange]);

    const getStatusIcon = (server: MCPInstalledServer) => {
        switch (server.status) {
            case 'connected':
                return <CheckCircle size={12} className="text-emerald-600/70" />;
            case 'connecting':
                return <Loader2 size={12} className="animate-spin text-muted-foreground" />;
            case 'error':
                return <AlertCircle size={12} className="text-red-500" />;
            default:
                return <Server size={12} className="text-muted-foreground" />;
        }
    };

    const handleOpenSettings = useCallback(() => {
        // Navigate to settings MCP tab
        if (window.settings?.openWindow) {
            window.settings.openWindow();
        }
    }, []);

    const handleRefresh = useCallback(async () => {
        setIsRefreshing(true);
        try {
            await refreshMCPClient();
            // Revalidate MCP servers list from database
            await mutateMCPServers();
        } finally {
            setIsRefreshing(false);
        }
    }, [refreshMCPClient, mutateMCPServers]);

    return (
        <HoverCard openDelay={80} closeDelay={120}>
            <HoverCardTrigger asChild>
                <div>
                    <Action
                        label={t('chat.mcp.button')}
                        disabled={disabled}
                        className={cn(selectedCount > 0 ? 'bg-primary/10 text-primary hover:text-primary focus-visible:text-primary' : 'text-muted-foreground')}
                    >
                        <Plug className="size-4" />
                        {selectedCount > 0 && (
                            <span className="absolute -top-0.5 -right-0.5 rounded-full bg-primary text-primary-foreground text-[9px] leading-none min-w-3.5 h-3.5 flex items-center justify-center">
                                {selectedCount}
                            </span>
                        )}
                    </Action>
                </div>
            </HoverCardTrigger>
            <HoverCardContent className="w-72 p-0 overflow-hidden" sideOffset={10} align="start">
                <div className="border-b px-4 py-3">
                    <div className="flex items-center justify-between">
                        <p className="text-sm font-medium leading-tight text-foreground">{t('chat.mcp.title')}</p>
                        <div className="flex items-center gap-1">
                            <Tooltip>
                                <TooltipTrigger asChild>
                                    <Button
                                        size="icon"
                                        variant="ghost"
                                        type="button"
                                        className="size-7"
                                        onClick={handleRefresh}
                                        disabled={isRefreshing}
                                        aria-label={t('chat.mcp.refresh')}
                                    >
                                        <RefreshCw className={cn('size-4', isRefreshing && 'animate-spin')} />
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
                                        className="size-7"
                                        onClick={handleOpenSettings}
                                        aria-label={t('chat.mcp.openSettings')}
                                    >
                                        <Settings className="size-4" />
                                    </Button>
                                </TooltipTrigger>
                                <TooltipContent side="bottom">
                                    <p>{t('chat.mcp.openSettings')}</p>
                                </TooltipContent>
                            </Tooltip>
                        </div>
                    </div>
                    <p className="mt-1 text-xs text-muted-foreground leading-snug">{t('chat.mcp.description')}</p>
                    {hasServers && (
                        <div className="mt-2 flex flex-wrap gap-2">
                            <Button size="sm" variant="secondary" type="button" onClick={handleSelectAll} disabled={disabled}>
                                {t('chat.mcp.selectAll')}
                            </Button>
                            <Button size="sm" variant="ghost" type="button" onClick={handleClearAll} disabled={disabled}>
                                {t('chat.mcp.clearAll')}
                            </Button>
                        </div>
                    )}
                </div>

                {isLoading ? (
                    <div className="flex items-center justify-center py-8">
                        <Loader2 className="h-6 w-6 animate-spin text-muted-foreground" />
                    </div>
                ) : !hasServers ? (
                    <div className="px-4 py-6 text-center">
                        <Server className="mx-auto h-8 w-8 text-muted-foreground/50 mb-2" />
                        <p className="text-sm text-muted-foreground">{t('chat.mcp.noServers')}</p>
                        <Button size="sm" variant="outline" className="mt-3" onClick={handleOpenSettings}>
                            {t('chat.mcp.installServers')}
                        </Button>
                    </div>
                ) : (
                    <ScrollArea className="h-[200px]">
                        <div className="p-2 space-y-1">
                            {enabledServers.map(server => {
                                const isSelected = selectedMCPServers.includes(server.id);
                                return (
                                    <div
                                        key={server.id}
                                        className={cn(
                                            'flex items-center gap-3 px-3 py-2 rounded-md transition-colors',
                                            'hover:bg-primary/10',
                                            isSelected && 'bg-primary/5'
                                        )}
                                    >
                                        <Switch
                                            checked={isSelected}
                                            onCheckedChange={checked => handleToggle(server.id, checked)}
                                            disabled={disabled}
                                            className="data-[state=checked]:bg-primary"
                                        />
                                        <div className="flex-1 min-w-0">
                                            <div className="flex items-center gap-1.5">
                                                {getStatusIcon(server)}
                                                <span className="text-sm font-medium truncate">{server.name}</span>
                                            </div>
                                            {server.description && <p className="text-xs text-muted-foreground truncate mt-0.5">{server.description}</p>}
                                        </div>
                                        {server.status === 'error' && server.lastError && (
                                            <Badge variant="destructive" className="text-[10px] px-1.5 py-0">
                                                {t('chat.mcp.error')}
                                            </Badge>
                                        )}
                                    </div>
                                );
                            })}
                        </div>
                    </ScrollArea>
                )}
            </HoverCardContent>
        </HoverCard>
    );
}
