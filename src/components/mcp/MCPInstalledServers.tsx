import { useState } from 'react';
import { useMCPServers, useI18n } from '@/hooks';
import { useMCPClientResources } from '@/hooks/useMCPClientResources';
import { Button } from '@/components/ui/button';
import { Badge } from '@/components/ui/badge';
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card';
import { OverflowContainer } from '@/components/ui/overflow-container';
import {
    AlertDialog,
    AlertDialogAction,
    AlertDialogCancel,
    AlertDialogContent,
    AlertDialogDescription,
    AlertDialogFooter,
    AlertDialogHeader,
    AlertDialogTitle,
} from '@/components/ui/alert-dialog';
import { Server, Trash2, Settings, Plus, AlertCircle, CheckCircle, Loader2, PlugZap, FolderOpen } from 'lucide-react';
import type { MCPInstalledServer } from '@/types/mcp';
import { isStdioConfig, isRemoteConfig } from '@/types/mcp';
import { MCPServerEditDialog } from './MCPServerEditDialog';
import { MCPAddServerDialog } from './MCPAddServerDialog';
import { MCPOAuthBadge } from './MCPOAuthBadge';
import { MCPResourceViewer } from './MCPResourceViewer';

const AUTH_HEADER_NAMES = new Set(['authorization', 'x-api-key', 'api-key', 'x-auth-token']);

/** True when the config already carries a usable auth header (e.g. a PAT), so OAuth is redundant. */
function hasStaticAuthHeader(headers?: Record<string, string>): boolean {
    if (!headers) return false;
    return Object.entries(headers).some(([key, value]) => AUTH_HEADER_NAMES.has(key.trim().toLowerCase()) && !!value?.trim() && !value.includes('${'));
}

export function MCPInstalledServers() {
    const { t } = useI18n();
    const { mcpServers, isLoading, deleteMCPServer, reconnectMCPServer, reconnectingServers } = useMCPServers();
    const { mcpResources } = useMCPClientResources();

    const [serverToDelete, setServerToDelete] = useState<MCPInstalledServer | null>(null);
    const [serverToEdit, setServerToEdit] = useState<MCPInstalledServer | null>(null);
    const [isAddDialogOpen, setIsAddDialogOpen] = useState(false);
    const [isDeleting, setIsDeleting] = useState(false);
    const [isResourceViewerOpen, setIsResourceViewerOpen] = useState(false);

    // Count resources per server
    const resourceCountByServer = mcpResources.reduce(
        (acc, resource) => {
            acc[resource.serverName] = (acc[resource.serverName] || 0) + 1;
            return acc;
        },
        {} as Record<string, number>
    );

    const handleDelete = async () => {
        if (!serverToDelete) return;

        setIsDeleting(true);
        try {
            await deleteMCPServer(serverToDelete.id);
        } catch (err) {
            console.error('Failed to delete server:', err);
        } finally {
            setIsDeleting(false);
            setServerToDelete(null);
        }
    };

    const getStatusBadge = (server: MCPInstalledServer) => {
        switch (server.status) {
            case 'connected':
                return (
                    <Badge variant="outline" className="text-emerald-600/80 border-emerald-600/30">
                        <CheckCircle size={12} className="mr-1" />
                        {t('settings.mcp.statusConnected')}
                    </Badge>
                );
            case 'connecting':
                return (
                    <Badge variant="secondary">
                        <Loader2 size={12} className="mr-1 animate-spin" />
                        {t('settings.mcp.statusConnecting')}
                    </Badge>
                );
            case 'error':
                return (
                    <Badge variant="destructive">
                        <AlertCircle size={12} className="mr-1" />
                        {t('settings.mcp.statusError')}
                    </Badge>
                );
            default:
                return (
                    <Badge variant="outline">
                        <Server size={12} className="mr-1" />
                        {t('settings.mcp.statusDisconnected')}
                    </Badge>
                );
        }
    };

    if (isLoading) {
        return (
            <div className="flex items-center justify-center py-12">
                <Loader2 className="h-8 w-8 animate-spin text-muted-foreground" />
            </div>
        );
    }

    return (
        <div className="space-y-4">
            {/* Header */}
            <div className="flex items-center justify-between pr-4">
                <div>
                    <p className="text-sm text-muted-foreground">
                        {mcpServers.length === 0 ? t('settings.mcp.noServersInstalled') : t('settings.mcp.serversCount', { count: mcpServers.length })}
                    </p>
                </div>
                <div className="flex items-center gap-2">
                    {mcpResources.length > 0 && (
                        <Button variant="outline" className="h-9" onClick={() => setIsResourceViewerOpen(true)}>
                            <FolderOpen size={16} className="mr-1" />
                            {t('settings.mcp.viewResources', 'Resources')} ({mcpResources.length})
                        </Button>
                    )}
                    <Button className="h-9" onClick={() => setIsAddDialogOpen(true)}>
                        <Plus size={16} className="mr-1" />
                        {t('settings.mcp.addServer')}
                    </Button>
                </div>
            </div>

            {/* Server List */}
            {mcpServers.length === 0 ? (
                <div className="text-center py-12 text-muted-foreground">
                    <Server size={48} className="mx-auto mb-4 opacity-50" />
                    <p>{t('settings.mcp.noServersHint')}</p>
                </div>
            ) : (
                <OverflowContainer className="h-[400px] pr-4">
                    <div className="space-y-3">
                        {mcpServers.map(server => (
                            <Card key={server.id} className="gap-2 py-4">
                                <CardHeader className="pb-0">
                                    <div className="flex items-start justify-between">
                                        <div className={server.description ? 'space-y-1' : ''}>
                                            <CardTitle className="text-base flex items-center gap-2">
                                                {server.name}
                                                {getStatusBadge(server)}
                                                {resourceCountByServer[server.name] > 0 && (
                                                    <Badge variant="secondary" className="text-xs">
                                                        <FolderOpen size={10} className="mr-1" />
                                                        {resourceCountByServer[server.name]} {t('settings.mcp.resourcesLabel', 'resources')}
                                                    </Badge>
                                                )}
                                                {isRemoteConfig(server.config) && (
                                                    <MCPOAuthBadge
                                                        serverId={server.id}
                                                        serverName={server.name}
                                                        serverUrl={server.config.url}
                                                        hasStaticAuthHeader={hasStaticAuthHeader(server.config.headers)}
                                                    />
                                                )}
                                            </CardTitle>
                                            {server.description && <CardDescription className="text-xs">{server.description}</CardDescription>}
                                        </div>
                                    </div>
                                </CardHeader>
                                <CardContent className="pt-0">
                                    <div className="flex items-center justify-between">
                                        <code className="text-xs bg-muted px-2 py-1 rounded max-w-[60%] truncate">
                                            {isStdioConfig(server.config) ? (
                                                <>
                                                    {server.config.command}
                                                    {server.config.args && server.config.args.length > 0 && (
                                                        <span className="text-muted-foreground"> {server.config.args.join(' ')}</span>
                                                    )}
                                                </>
                                            ) : isRemoteConfig(server.config) ? (
                                                <span className="text-muted-foreground">{server.config.url}</span>
                                            ) : null}
                                        </code>
                                        <div className="flex items-center gap-1">
                                            {server.status !== 'connected' && (
                                                <Button
                                                    variant="ghost"
                                                    size="icon"
                                                    className="h-8 w-8"
                                                    onClick={() => reconnectMCPServer(server.name).catch(() => {})}
                                                    disabled={reconnectingServers.has(server.name)}
                                                    title={t('settings.mcp.connect')}
                                                >
                                                    {reconnectingServers.has(server.name) ? (
                                                        <Loader2 size={14} className="animate-spin" />
                                                    ) : (
                                                        <PlugZap size={14} />
                                                    )}
                                                </Button>
                                            )}
                                            <Button variant="ghost" size="icon" className="h-8 w-8" onClick={() => setServerToEdit(server)}>
                                                <Settings size={14} />
                                            </Button>
                                            <Button
                                                variant="ghost"
                                                size="icon"
                                                className="h-8 w-8 text-muted-foreground hover:text-red-500"
                                                onClick={() => setServerToDelete(server)}
                                            >
                                                <Trash2 size={14} />
                                            </Button>
                                        </div>
                                    </div>
                                    {server.lastError && (
                                        <div className="mt-2 p-2 bg-red-500/10 border border-red-500/20 rounded text-xs text-red-500">
                                            <div className="flex items-start gap-1.5">
                                                <AlertCircle size={12} className="mt-0.5 shrink-0" />
                                                <span className="break-all">{server.lastError}</span>
                                            </div>
                                        </div>
                                    )}
                                </CardContent>
                            </Card>
                        ))}
                    </div>
                </OverflowContainer>
            )}

            {/* Delete Confirmation Dialog */}
            <AlertDialog open={!!serverToDelete} onOpenChange={() => setServerToDelete(null)}>
                <AlertDialogContent>
                    <AlertDialogHeader>
                        <AlertDialogTitle>{t('settings.mcp.deleteConfirmTitle')}</AlertDialogTitle>
                        <AlertDialogDescription>{t('settings.mcp.deleteConfirmDesc', { name: serverToDelete?.name })}</AlertDialogDescription>
                    </AlertDialogHeader>
                    <AlertDialogFooter>
                        <AlertDialogCancel disabled={isDeleting}>{t('common.cancel')}</AlertDialogCancel>
                        <AlertDialogAction
                            onClick={handleDelete}
                            disabled={isDeleting}
                            className="border border-destructive bg-transparent text-destructive hover:bg-destructive hover:text-white"
                        >
                            {isDeleting ? <Loader2 size={16} className="mr-2 animate-spin" /> : <Trash2 size={16} className="mr-2" />}
                            {t('common.delete')}
                        </AlertDialogAction>
                    </AlertDialogFooter>
                </AlertDialogContent>
            </AlertDialog>

            {/* Edit Dialog */}
            {serverToEdit && <MCPServerEditDialog server={serverToEdit} open={!!serverToEdit} onOpenChange={() => setServerToEdit(null)} />}

            {/* Add Server Dialog */}
            <MCPAddServerDialog open={isAddDialogOpen} onOpenChange={setIsAddDialogOpen} />

            {/* Resource Viewer Dialog */}
            <MCPResourceViewer open={isResourceViewerOpen} onOpenChange={setIsResourceViewerOpen} />
        </div>
    );
}
