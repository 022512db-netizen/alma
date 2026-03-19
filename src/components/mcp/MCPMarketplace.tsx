import { useState } from 'react';
import { useMCPMarketplace, useMCPServers, useI18n } from '@/hooks';
import { Input } from '@/components/ui/input';
import { Button } from '@/components/ui/button';
import { Badge } from '@/components/ui/badge';
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card';
import { OverflowContainer } from '@/components/ui/overflow-container';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select';
import { Search, ExternalLink, CheckCircle, Download, Loader2, RefreshCw, Plus } from 'lucide-react';
import type { MCPRegistryServer } from '@/types/mcp';
import { MCPInstallDialog } from './MCPInstallDialog';
import { MCPAddServerDialog } from './MCPAddServerDialog';

export function MCPMarketplace() {
    const { t } = useI18n();
    const { servers, categories, selectedCategory, setSelectedCategory, searchQuery, setSearchQuery, isLoading, isValidating, error, mutate } =
        useMCPMarketplace();

    const { mcpServers } = useMCPServers();
    const [selectedServer, setSelectedServer] = useState<MCPRegistryServer | null>(null);
    const [isInstallDialogOpen, setIsInstallDialogOpen] = useState(false);
    const [isAddDialogOpen, setIsAddDialogOpen] = useState(false);

    // Check if server is installed by name (config file uses server name as key)
    const installedServerNames = new Set(mcpServers.map(s => s.name));

    const handleInstall = (server: MCPRegistryServer) => {
        setSelectedServer(server);
        setIsInstallDialogOpen(true);
    };

    if (error) {
        return (
            <div className="flex flex-col items-center justify-center py-12 text-center">
                <p className="text-red-500 mb-4">{t('settings.mcp.fetchError')}</p>
                <Button variant="outline" onClick={() => mutate()}>
                    <RefreshCw size={16} className="mr-2" />
                    {t('common.refresh')}
                </Button>
            </div>
        );
    }

    return (
        <div className="space-y-4">
            {/* Search and Filter */}
            <div className="flex gap-3 pr-4">
                <div className="relative flex-1">
                    <Search className="absolute left-3 top-1/2 h-4 w-4 -translate-y-1/2 text-muted-foreground" />
                    <Input
                        placeholder={t('settings.mcp.searchPlaceholder')}
                        value={searchQuery}
                        onChange={e => setSearchQuery(e.target.value)}
                        className="h-9 pl-9"
                    />
                </div>
                <Select value={selectedCategory || 'all'} onValueChange={v => setSelectedCategory(v === 'all' ? null : v)}>
                    <SelectTrigger className="h-9 w-[180px]">
                        <SelectValue placeholder={t('settings.mcp.allCategories')} />
                    </SelectTrigger>
                    <SelectContent>
                        <SelectItem value="all">{t('settings.mcp.allCategories')}</SelectItem>
                        {categories.map(category => (
                            <SelectItem key={category} value={category}>
                                {category}
                            </SelectItem>
                        ))}
                    </SelectContent>
                </Select>
                <Button variant="outline" className="h-9 w-9 p-0 active:scale-95" onClick={() => mutate()} disabled={isValidating}>
                    <RefreshCw size={16} className={isValidating ? 'animate-spin' : ''} />
                </Button>
                <Button className="h-9" onClick={() => setIsAddDialogOpen(true)}>
                    <Plus size={16} className="mr-1" />
                    {t('settings.mcp.addServer')}
                </Button>
            </div>

            {/* Server List */}
            {isLoading ? (
                <div className="flex items-center justify-center py-12">
                    <Loader2 className="h-8 w-8 animate-spin text-muted-foreground" />
                </div>
            ) : servers.length === 0 ? (
                <div className="text-center py-12 text-muted-foreground">{t('settings.mcp.noServersFound')}</div>
            ) : (
                <OverflowContainer className="h-[400px] pr-4">
                    <div className="space-y-3">
                        {servers.map(server => {
                            const isInstalled = installedServerNames.has(server.name);
                            return (
                                <Card key={server.id} className="relative gap-2">
                                    <CardHeader className="pb-1">
                                        <div className="flex items-start justify-between">
                                            <div className="space-y-0.5">
                                                <CardTitle className="text-base flex items-center gap-2">
                                                    {server.name}
                                                    {server.verified && (
                                                        <Badge variant="secondary" className="text-xs">
                                                            <CheckCircle size={12} className="mr-1" />
                                                            {t('settings.mcp.verified')}
                                                        </Badge>
                                                    )}
                                                    {server.featured && <Badge className="text-xs">{t('settings.mcp.featured')}</Badge>}
                                                </CardTitle>
                                                <CardDescription className="text-xs">
                                                    {t('settings.mcp.by')} {server.author}
                                                    {server.category && <span className="ml-2 text-muted-foreground">• {server.category}</span>}
                                                </CardDescription>
                                            </div>
                                            <div className="flex items-center gap-2">
                                                {server.url && (
                                                    <Button
                                                        variant="ghost"
                                                        size="icon"
                                                        className="h-8 w-8"
                                                        onClick={() => window.systemFile?.openExternal(server.url!)}
                                                    >
                                                        <ExternalLink size={14} />
                                                    </Button>
                                                )}
                                                {isInstalled ? (
                                                    <Badge variant="outline" className="text-emerald-600/80 border-emerald-600/30">
                                                        <CheckCircle size={12} className="mr-1" />
                                                        {t('settings.mcp.installed')}
                                                    </Badge>
                                                ) : (
                                                    <Button size="sm" onClick={() => handleInstall(server)}>
                                                        <Download size={14} className="mr-1" />
                                                        {t('settings.mcp.install')}
                                                    </Button>
                                                )}
                                            </div>
                                        </div>
                                    </CardHeader>
                                    <CardContent className="pt-0">
                                        <p className="text-sm text-muted-foreground line-clamp-2">{server.description}</p>
                                        {server.tags && server.tags.length > 0 && (
                                            <div className="flex flex-wrap gap-1 mt-2">
                                                {server.tags.slice(0, 5).map(tag => (
                                                    <Badge key={tag} variant="outline" className="text-xs">
                                                        {tag}
                                                    </Badge>
                                                ))}
                                                {server.tags.length > 5 && (
                                                    <Badge variant="outline" className="text-xs">
                                                        +{server.tags.length - 5}
                                                    </Badge>
                                                )}
                                            </div>
                                        )}
                                    </CardContent>
                                </Card>
                            );
                        })}
                    </div>
                </OverflowContainer>
            )}

            {/* Install Dialog */}
            {selectedServer && <MCPInstallDialog server={selectedServer} open={isInstallDialogOpen} onOpenChange={setIsInstallDialogOpen} />}

            {/* Add Server Dialog */}
            <MCPAddServerDialog open={isAddDialogOpen} onOpenChange={setIsAddDialogOpen} />
        </div>
    );
}
