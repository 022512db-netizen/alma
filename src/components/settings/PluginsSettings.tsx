import { useEffect, useState } from 'react';
import { usePlugins } from '@/hooks/usePlugins';
import { useI18n } from '@/hooks';
import { pluginsApiClient } from '@/services';
import useSWR, { useSWRConfig } from 'swr';
import { Button } from '@/components/ui/button';
import { Badge } from '@/components/ui/badge';
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card';
import { OverflowContainer } from '@/components/ui/overflow-container';
import { Switch } from '@/components/ui/switch';
import { Input } from '@/components/ui/input';
import { NumberField } from '@/components/ui/number-field';
import { Label } from '@/components/ui/label';
import { Textarea } from '@/components/ui/textarea';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select';
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs';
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
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog';
import { Collapsible, CollapsibleContent, CollapsibleTrigger } from '@/components/ui/collapsible';
import {
    Puzzle,
    Trash2,
    RefreshCw,
    FolderOpen,
    Loader2,
    ChevronDown,
    Globe,
    Folder,
    Package,
    Store,
    Shield,
    Settings2,
    AlertTriangle,
    Plus,
    Link,
    Download,
    Star,
    Check,
    ExternalLink,
    Search,
    ArrowUpCircle,
    Info,
} from 'lucide-react';
import type { PluginInfo, PluginSource, PluginUpdateInfo } from '@/services/pluginsApiClient';
import { settingsSyncClient } from '@/lib/settingsSync';
import { PathChip } from './PathChip';

// Marketplace plugin type from registry
interface MarketplacePlugin {
    id: string;
    name: string;
    version: string;
    description: string;
    author: {
        name: string;
        email?: string;
    };
    type: string[];
    tags: string[];
    repository: string;
    path: string;
    homepage?: string;
    downloads: number;
    rating: number;
    featured: boolean;
}

interface MarketplaceRegistry {
    version: string;
    lastUpdated: string;
    plugins: MarketplacePlugin[];
}

const MARKETPLACE_REGISTRY_URL = 'https://raw.githubusercontent.com/yetone/alma-plugins/main/registry.json';

const sourceIcons: Record<PluginSource, typeof Globe> = {
    global: Globe,
    local: Folder,
    npm: Package,
    url: Globe,
    marketplace: Store,
};

// Fetch marketplace registry
const fetchMarketplaceRegistry = async (): Promise<MarketplaceRegistry> => {
    const response = await fetch(MARKETPLACE_REGISTRY_URL, {
        cache: 'no-store', // Bypass browser cache
    });
    if (!response.ok) {
        throw new Error('Failed to fetch marketplace registry');
    }
    return response.json();
};

export function PluginsSettings() {
    const { t } = useI18n();
    const { mutate: globalMutate } = useSWRConfig();
    const { plugins, isLoading, enablePlugin, disablePlugin, uninstallPlugin, refreshPlugins, mutate } = usePlugins();
    const { data: pluginsPath } = useSWR('plugins-path', () => pluginsApiClient.getPluginsPath());

    // Marketplace data
    const {
        data: marketplace,
        isLoading: isLoadingMarketplace,
        error: marketplaceError,
        mutate: mutateMarketplace,
    } = useSWR<MarketplaceRegistry>('marketplace-registry', fetchMarketplaceRegistry, {
        revalidateOnFocus: false,
        dedupingInterval: 60000, // 1 minute
    });

    const [activeTab, setActiveTab] = useState<'installed' | 'marketplace'>('installed');
    const [pluginToDelete, setPluginToDelete] = useState<PluginInfo | null>(null);
    const [isDeleting, setIsDeleting] = useState(false);
    const [isRefreshing, setIsRefreshing] = useState(false);
    const [expandedPlugin, setExpandedPlugin] = useState<string | null>(null);
    const [togglingPlugins, setTogglingPlugins] = useState<Set<string>>(new Set());
    const [marketplaceSearch, setMarketplaceSearch] = useState('');
    const [categoryFilter, setCategoryFilter] = useState<string>(() => {
        if (typeof window !== 'undefined') {
            const w = window as { __almaPendingPluginCategory?: string };
            if (w.__almaPendingPluginCategory) {
                return w.__almaPendingPluginCategory;
            }
        }
        return 'all';
    });

    // Consume the one-shot navigation intent after mount, so a later MANUAL
    // visit to the Plugins page defaults to the 'all' category again.
    useEffect(() => {
        if (typeof window !== 'undefined') {
            const w = window as { __almaPendingPluginCategory?: string };
            if (w.__almaPendingPluginCategory) {
                delete w.__almaPendingPluginCategory;
            }
        }
    }, []);
    const [installingPlugins, setInstallingPlugins] = useState<Set<string>>(new Set());
    const [marketplaceInstallError, setMarketplaceInstallError] = useState<string | null>(null);
    const [updatingPlugins, setUpdatingPlugins] = useState<Set<string>>(new Set());

    // Check for plugin updates
    const { data: availableUpdates, mutate: mutateUpdates } = useSWR<PluginUpdateInfo[]>(
        plugins.length > 0 ? 'plugin-updates' : null,
        () => pluginsApiClient.checkForUpdates(),
        {
            revalidateOnFocus: false,
            dedupingInterval: 300000, // 5 minutes
        }
    );

    // Create a map of plugin ID to update info for quick lookup
    const updatesMap = new Map(availableUpdates?.map(u => [u.pluginId, u]) || []);

    // Follow update broadcasts from the periodic checker / other windows so the
    // page reflects newly detected updates while it is already open
    useEffect(() => {
        return settingsSyncClient.addSettingsListener(message => {
            if (message.type === 'plugin_updates_available') {
                mutateUpdates(message.data, { revalidate: false });
            }
        });
    }, [mutateUpdates]);

    // Install dialog state
    const [isInstallDialogOpen, setIsInstallDialogOpen] = useState(false);
    const [installSource, setInstallSource] = useState<'url' | 'npm' | 'local'>('url');
    const [installInput, setInstallInput] = useState('');
    const [isInstalling, setIsInstalling] = useState(false);
    const [installError, setInstallError] = useState<string | null>(null);
    const [togglingPermissions, setTogglingPermissions] = useState<Set<string>>(new Set());

    // Configuration dialog state
    const [configPlugin, setConfigPlugin] = useState<PluginInfo | null>(null);
    const [configValues, setConfigValues] = useState<Record<string, unknown>>({});
    const [isSavingConfig, setIsSavingConfig] = useState(false);
    const [configError, setConfigError] = useState<string | null>(null);

    const installedPluginIds = new Set(plugins.map(p => p.id));

    const handleTogglePermission = async (plugin: PluginInfo, permission: string, currentlyGranted: boolean) => {
        const key = `${plugin.id}:${permission}`;
        setTogglingPermissions(prev => new Set(prev).add(key));
        try {
            await pluginsApiClient.updatePluginPermission(plugin.id, {
                permission,
                status: currentlyGranted ? 'denied' : 'granted',
            });
            await mutate();
        } catch (err) {
            console.error('Failed to toggle permission:', err);
        } finally {
            setTogglingPermissions(prev => {
                const next = new Set(prev);
                next.delete(key);
                return next;
            });
        }
    };

    const handleToggle = async (plugin: PluginInfo, enabled: boolean) => {
        setTogglingPlugins(prev => new Set(prev).add(plugin.id));
        try {
            if (enabled) {
                await enablePlugin(plugin.id);
            } else {
                await disablePlugin(plugin.id);
            }
        } catch (err) {
            console.error('Failed to toggle plugin:', err);
        } finally {
            setTogglingPlugins(prev => {
                const next = new Set(prev);
                next.delete(plugin.id);
                return next;
            });
        }
    };

    const handleDelete = async () => {
        if (!pluginToDelete) return;

        setIsDeleting(true);
        try {
            await uninstallPlugin(pluginToDelete.id);
        } catch (err) {
            console.error('Failed to uninstall plugin:', err);
        } finally {
            setIsDeleting(false);
            setPluginToDelete(null);
        }
    };

    const handleOpenPluginsFolder = () => {
        if (pluginsPath && window.systemFile?.openExternal) {
            window.systemFile.openExternal(`file://${pluginsPath}`);
        }
    };

    const handleRefresh = async () => {
        setIsRefreshing(true);
        try {
            // Force revalidate marketplace by passing undefined and revalidate option
            await Promise.all([refreshPlugins(), mutateMarketplace(undefined, { revalidate: true }), mutateUpdates(undefined, { revalidate: true })]);
            // Also refresh providers cache since plugins may have registered/unregistered providers
            // Use a small delay to allow async provider registration to complete
            setTimeout(() => {
                globalMutate('/api/providers');
            }, 500);
        } catch (err) {
            console.error('Failed to refresh:', err);
        } finally {
            setIsRefreshing(false);
        }
    };

    const handleUpdatePlugin = async (pluginId: string) => {
        setUpdatingPlugins(prev => new Set(prev).add(pluginId));
        try {
            await pluginsApiClient.updatePlugin(pluginId);
            await Promise.all([mutate(), mutateUpdates(undefined, { revalidate: true })]);
        } catch (err) {
            console.error('Failed to update plugin:', err);
        } finally {
            setUpdatingPlugins(prev => {
                const next = new Set(prev);
                next.delete(pluginId);
                return next;
            });
        }
    };

    const handleUpdateAll = async () => {
        // Sequential on purpose: each update deactivates/reloads plugins in the
        // main process, and concurrent reloads would race each other
        for (const update of availableUpdates ?? []) {
            await handleUpdatePlugin(update.pluginId);
        }
    };

    const handleOpenInstallDialog = () => {
        setInstallInput('');
        setInstallError(null);
        setInstallSource('url');
        setIsInstallDialogOpen(true);
    };

    const handleInstall = async () => {
        if (!installInput.trim()) {
            setInstallError(t('settings.plugins.installErrorEmpty', 'Please enter a valid source'));
            return;
        }

        setIsInstalling(true);
        setInstallError(null);

        try {
            const source: PluginSource = installSource === 'url' ? 'url' : installSource === 'npm' ? 'npm' : 'local';
            await pluginsApiClient.installPlugin({
                sourcePath: installInput.trim(),
                source,
            });

            await mutate();
            setIsInstallDialogOpen(false);
            setInstallInput('');
        } catch (err) {
            console.error('Failed to install plugin:', err);
            setInstallError(err instanceof Error ? err.message : t('settings.plugins.installErrorUnknown', 'Failed to install plugin'));
        } finally {
            setIsInstalling(false);
        }
    };

    const handleInstallFromMarketplace = async (plugin: MarketplacePlugin) => {
        setInstallingPlugins(prev => new Set(prev).add(plugin.id));
        setMarketplaceInstallError(null);
        try {
            // Install from the GitHub repository using the proper URL format
            // The backend will parse this and download from raw.githubusercontent.com
            const installUrl = `${plugin.repository}/tree/main/${plugin.path}`;
            await pluginsApiClient.installPlugin({
                sourcePath: installUrl,
                source: 'marketplace',
            });
            await mutate();
        } catch (err) {
            console.error('Failed to install plugin from marketplace:', err);
            const errorMessage = err instanceof Error ? err.message : 'Failed to install plugin';
            setMarketplaceInstallError(`Failed to install ${plugin.name}: ${errorMessage}`);
        } finally {
            setInstallingPlugins(prev => {
                const next = new Set(prev);
                next.delete(plugin.id);
                return next;
            });
        }
    };

    const handleOpenConfiguration = (plugin: PluginInfo) => {
        setConfigPlugin(plugin);
        setConfigValues({ ...plugin.settings });
        setConfigError(null);
    };

    const handleSaveConfiguration = async () => {
        if (!configPlugin) return;

        setIsSavingConfig(true);
        setConfigError(null);

        try {
            await pluginsApiClient.updatePluginSettings(configPlugin.id, configValues);
            await mutate();
            setConfigPlugin(null);
        } catch (err) {
            console.error('Failed to save plugin settings:', err);
            setConfigError(err instanceof Error ? err.message : t('settings.plugins.configSaveError', 'Failed to save settings'));
        } finally {
            setIsSavingConfig(false);
        }
    };

    const handleConfigValueChange = (key: string, value: unknown) => {
        setConfigValues(prev => ({ ...prev, [key]: value }));
    };

    const getPluginTypes = (plugin: PluginInfo): string[] => {
        const types = plugin.type;
        return Array.isArray(types) ? types : [types];
    };

    // A plugin counts as a "provider" plugin if it declares the provider type
    // or contributes one or more providers via its manifest.
    const isProviderPlugin = (plugin: PluginInfo): boolean =>
        getPluginTypes(plugin).includes('provider') || (plugin.manifest.contributes?.providers?.length ?? 0) > 0;

    const matchesInstalledCategory = (plugin: PluginInfo): boolean => {
        if (categoryFilter === 'all') return true;
        if (categoryFilter === 'provider') return isProviderPlugin(plugin);
        return getPluginTypes(plugin).includes(categoryFilter);
    };

    const matchesMarketplaceCategory = (plugin: MarketplacePlugin): boolean => {
        if (categoryFilter === 'all') return true;
        return plugin.type.includes(categoryFilter);
    };

    // Filter marketplace plugins (by category, then by search query)
    const filteredMarketplacePlugins =
        marketplace?.plugins.filter(plugin => {
            if (!matchesMarketplaceCategory(plugin)) return false;
            if (!marketplaceSearch.trim()) return true;
            const search = marketplaceSearch.toLowerCase();
            return (
                plugin.name.toLowerCase().includes(search) ||
                plugin.description.toLowerCase().includes(search) ||
                plugin.tags.some(tag => tag.toLowerCase().includes(search))
            );
        }) ?? [];

    // Group plugins by source (filtered by the selected category)
    const globalPlugins = plugins.filter(p => p.source === 'global' && matchesInstalledCategory(p));
    const localPlugins = plugins.filter(p => p.source === 'local' && matchesInstalledCategory(p));
    const npmPlugins = plugins.filter(p => p.source === 'npm' && matchesInstalledCategory(p));
    const marketplacePlugins = plugins.filter(p => p.source === 'marketplace' && matchesInstalledCategory(p));
    const filteredInstalledCount = globalPlugins.length + localPlugins.length + npmPlugins.length + marketplacePlugins.length;

    // Build the list of category chips from the plugin types actually present
    const CATEGORY_ORDER = ['provider', 'tool', 'ui', 'theme', 'transform', 'integration', 'composite'];
    const presentTypes = new Set<string>();
    plugins.forEach(p => getPluginTypes(p).forEach(type => presentTypes.add(type)));
    marketplace?.plugins.forEach(p => p.type.forEach(type => presentTypes.add(type)));
    const categoryOptions = ['all', ...CATEGORY_ORDER.filter(type => presentTypes.has(type))];
    const categoryLabels: Record<string, string> = {
        all: t('settings.plugins.categoryAll', 'All'),
        provider: t('settings.plugins.categoryProvider', 'Providers'),
        tool: t('settings.plugins.categoryTool', 'Tools'),
        ui: t('settings.plugins.categoryUi', 'UI'),
        theme: t('settings.plugins.categoryTheme', 'Themes'),
        transform: t('settings.plugins.categoryTransform', 'Transforms'),
        integration: t('settings.plugins.categoryIntegration', 'Integrations'),
        composite: t('settings.plugins.categoryComposite', 'Composite'),
    };
    const getCategoryLabel = (cat: string) => categoryLabels[cat] ?? cat;

    const getAuthorName = (plugin: PluginInfo): string => {
        if (typeof plugin.author === 'string') return plugin.author;
        return plugin.author.name;
    };

    const renderPluginCard = (plugin: PluginInfo) => {
        const SourceIcon = sourceIcons[plugin.source];
        const isToggling = togglingPlugins.has(plugin.id);
        const isUpdating = updatingPlugins.has(plugin.id);
        const hasError = plugin.status === 'error';
        const grantedPermissions = plugin.permissions.filter(p => p.status === 'granted').length;
        const totalPermissions = plugin.manifest.permissions?.length ?? 0;
        const updateInfo = updatesMap.get(plugin.id);
        const hasUpdate = !!updateInfo;

        return (
            <Card key={plugin.id} className={`gap-2 py-3 ${hasError ? 'border-destructive/50' : ''}`}>
                <CardHeader className="pb-0 pt-0">
                    <div className="flex items-start justify-between">
                        <div className="space-y-1 flex-1 min-w-0">
                            <CardTitle className="text-sm flex items-center gap-2">
                                <span className="truncate">{plugin.name}</span>
                                <Badge variant="outline" className="text-xs shrink-0">
                                    v{plugin.version}
                                </Badge>
                                {hasUpdate && (
                                    <Badge variant="default" className="text-xs shrink-0 bg-primary">
                                        <ArrowUpCircle size={10} className="mr-1" />v{updateInfo.latestVersion}
                                    </Badge>
                                )}
                                {getPluginTypes(plugin).map(type => (
                                    <Badge key={type} variant="secondary" className="text-xs shrink-0">
                                        {type}
                                    </Badge>
                                ))}
                                {hasError && (
                                    <Badge variant="destructive" className="text-xs shrink-0">
                                        <AlertTriangle size={10} className="mr-1" />
                                        Error
                                    </Badge>
                                )}
                            </CardTitle>
                            <CardDescription className="text-xs line-clamp-2">{plugin.description}</CardDescription>
                            <div className="flex items-center gap-2 text-xs text-muted-foreground">
                                <span>by {getAuthorName(plugin)}</span>
                                {totalPermissions > 0 && (
                                    <>
                                        <span>•</span>
                                        <span className="flex items-center gap-1">
                                            <Shield size={10} />
                                            {grantedPermissions}/{totalPermissions} permissions
                                        </span>
                                    </>
                                )}
                            </div>
                        </div>
                        <div className="flex items-center gap-2 ml-2 shrink-0">
                            {isToggling ? (
                                <Loader2 size={16} className="animate-spin text-muted-foreground" />
                            ) : (
                                <Switch checked={plugin.enabled} onCheckedChange={checked => handleToggle(plugin, checked)} />
                            )}
                        </div>
                    </div>
                </CardHeader>
                <CardContent className="pt-0 pb-0">
                    {/* Show error message prominently outside collapsible */}
                    {hasError && plugin.error && (
                        <div className="mb-2 p-2 bg-destructive/10 border border-destructive/20 rounded text-xs text-destructive">
                            <span className="font-medium">Error: </span>
                            {plugin.error}
                        </div>
                    )}
                    <Collapsible open={expandedPlugin === plugin.id} onOpenChange={open => setExpandedPlugin(open ? plugin.id : null)}>
                        <div className="flex items-center justify-between">
                            <div className="flex items-center gap-1">
                                <CollapsibleTrigger asChild>
                                    <Button variant="ghost" size="sm" className="h-6 px-2 text-xs text-muted-foreground">
                                        <ChevronDown size={12} className={`mr-1 transition-transform ${expandedPlugin === plugin.id ? 'rotate-180' : ''}`} />
                                        {t('settings.plugins.viewDetails', 'View Details')}
                                    </Button>
                                </CollapsibleTrigger>
                                {plugin.manifest.contributes?.configuration && (
                                    <Button
                                        variant="ghost"
                                        size="sm"
                                        className="h-6 px-2 text-xs text-muted-foreground"
                                        onClick={() => handleOpenConfiguration(plugin)}
                                    >
                                        <Settings2 size={12} className="mr-1" />
                                        {t('settings.plugins.configuration', 'Configuration')}
                                    </Button>
                                )}
                            </div>
                            <div className="flex items-center gap-1">
                                <SourceIcon size={12} className="text-muted-foreground" />
                                <PathChip path={plugin.sourcePath} className="max-w-[240px]" />
                                {hasUpdate && (
                                    <Button
                                        variant="ghost"
                                        size="sm"
                                        className="h-6 px-2 text-xs text-primary hover:text-primary"
                                        onClick={() => handleUpdatePlugin(plugin.id)}
                                        disabled={isUpdating}
                                    >
                                        {isUpdating ? <Loader2 size={12} className="mr-1 animate-spin" /> : <ArrowUpCircle size={12} className="mr-1" />}
                                        {t('settings.plugins.update', 'Update')}
                                    </Button>
                                )}
                                {(plugin.source === 'global' || plugin.source === 'marketplace') && (
                                    <Button
                                        variant="ghost"
                                        size="icon"
                                        className="h-6 w-6 text-muted-foreground hover:text-red-500"
                                        onClick={() => setPluginToDelete(plugin)}
                                    >
                                        <Trash2 size={12} />
                                    </Button>
                                )}
                            </div>
                        </div>
                        <CollapsibleContent>
                            <div className="mt-2 space-y-3 pl-3">
                                {plugin.manifest.permissions && plugin.manifest.permissions.length > 0 && (
                                    <div className="space-y-1">
                                        <div className="text-xs font-medium flex items-center gap-1">
                                            <Shield size={12} />
                                            {t('settings.plugins.permissions', 'Permissions')}
                                        </div>
                                        <p className="text-xs text-muted-foreground mb-1">
                                            {t('settings.plugins.permissionsHint', 'Click to grant or revoke permissions')}
                                        </p>
                                        <div className="flex flex-wrap gap-1">
                                            {plugin.manifest.permissions.map(perm => {
                                                const permRecord = plugin.permissions.find(p => p.permission === perm);
                                                const isGranted = permRecord?.status === 'granted';
                                                const isToggling = togglingPermissions.has(`${plugin.id}:${perm}`);
                                                return (
                                                    <Badge
                                                        key={perm}
                                                        variant="outline"
                                                        className={`text-xs cursor-pointer transition-all ${
                                                            isGranted
                                                                ? 'bg-emerald-500/10 border-emerald-500/50 text-emerald-600 dark:text-emerald-400 hover:bg-emerald-500/20'
                                                                : 'hover:bg-muted border-dashed'
                                                        } ${isToggling ? 'opacity-50' : ''}`}
                                                        onClick={() => !isToggling && handleTogglePermission(plugin, perm, isGranted)}
                                                    >
                                                        {isToggling ? (
                                                            <Loader2 size={10} className="mr-1 animate-spin" />
                                                        ) : isGranted ? (
                                                            <Check size={10} className="mr-1" />
                                                        ) : null}
                                                        {perm}
                                                    </Badge>
                                                );
                                            })}
                                        </div>
                                    </div>
                                )}
                                <div className="p-2 bg-muted/50 rounded text-xs font-mono">
                                    <div>
                                        <span className="text-muted-foreground">ID:</span> {plugin.id}
                                    </div>
                                    <div>
                                        <span className="text-muted-foreground">Main:</span> {plugin.manifest.main}
                                    </div>
                                    <div>
                                        <span className="text-muted-foreground">Engine:</span> alma {plugin.manifest.engines.alma}
                                    </div>
                                    {plugin.manifest.homepage && (
                                        <div>
                                            <span className="text-muted-foreground">Homepage:</span>{' '}
                                            <a
                                                href="#"
                                                onClick={e => {
                                                    e.preventDefault();
                                                    window.systemFile?.openExternal?.(plugin.manifest.homepage!);
                                                }}
                                                className="text-primary hover:underline"
                                            >
                                                {plugin.manifest.homepage}
                                            </a>
                                        </div>
                                    )}
                                </div>
                            </div>
                        </CollapsibleContent>
                    </Collapsible>
                </CardContent>
            </Card>
        );
    };

    const renderMarketplacePluginCard = (plugin: MarketplacePlugin) => {
        const isInstalled = installedPluginIds.has(plugin.id);
        const isInstallingThis = installingPlugins.has(plugin.id);

        return (
            <Card key={plugin.id} className="gap-2 py-3">
                <CardHeader className="pb-0 pt-0">
                    <div className="flex items-start justify-between">
                        <div className="space-y-1 flex-1 min-w-0">
                            <CardTitle className="text-sm flex items-center gap-2">
                                <span className="truncate">{plugin.name}</span>
                                <Badge variant="outline" className="text-xs shrink-0">
                                    v{plugin.version}
                                </Badge>
                                {plugin.type.map(type => (
                                    <Badge key={type} variant="secondary" className="text-xs shrink-0">
                                        {type}
                                    </Badge>
                                ))}
                                {plugin.featured && (
                                    <Badge
                                        variant="outline"
                                        className="text-xs shrink-0 border-amber-500/50 text-amber-600 dark:text-amber-400 bg-amber-500/10"
                                    >
                                        <Star size={10} className="mr-1 fill-current" />
                                        Featured
                                    </Badge>
                                )}
                            </CardTitle>
                            <CardDescription className="text-xs line-clamp-2">{plugin.description}</CardDescription>
                            <div className="flex items-center gap-2 text-xs text-muted-foreground">
                                <span>by {plugin.author.name}</span>
                                {plugin.tags.length > 0 && (
                                    <>
                                        <span>•</span>
                                        <span className="flex items-center gap-1 flex-wrap">
                                            {plugin.tags.slice(0, 3).map(tag => (
                                                <span key={tag} className="text-muted-foreground">
                                                    #{tag}
                                                </span>
                                            ))}
                                        </span>
                                    </>
                                )}
                            </div>
                        </div>
                        <div className="flex items-center gap-2 ml-2 shrink-0">
                            {isInstalled ? (
                                <Badge variant="outline" className="text-xs text-emerald-600 dark:text-emerald-400 border-emerald-500/50 bg-emerald-500/10">
                                    <Check size={10} className="mr-1" />
                                    Installed
                                </Badge>
                            ) : (
                                <Button size="sm" variant="default" onClick={() => handleInstallFromMarketplace(plugin)} disabled={isInstallingThis}>
                                    {isInstallingThis ? <Loader2 size={14} className="mr-1 animate-spin" /> : <Download size={14} className="mr-1" />}
                                    Install
                                </Button>
                            )}
                        </div>
                    </div>
                </CardHeader>
                <CardContent className="pt-2 pb-0">
                    <div className="flex items-center gap-2">
                        <Button
                            variant="ghost"
                            size="sm"
                            className="h-6 px-2 text-xs text-muted-foreground"
                            onClick={() => window.systemFile?.openExternal?.(`${plugin.repository}/tree/main/${plugin.path}`)}
                        >
                            <ExternalLink size={12} className="mr-1" />
                            View Source
                        </Button>
                        {plugin.homepage && (
                            <Button
                                variant="ghost"
                                size="sm"
                                className="h-6 px-2 text-xs text-muted-foreground"
                                onClick={() => window.systemFile?.openExternal?.(plugin.homepage!)}
                            >
                                <Globe size={12} className="mr-1" />
                                Homepage
                            </Button>
                        )}
                    </div>
                </CardContent>
            </Card>
        );
    };

    const renderPluginGroup = (title: string, Icon: typeof Globe, groupPlugins: PluginInfo[]) => {
        if (groupPlugins.length === 0) return null;

        return (
            <div className="space-y-2">
                <div className="flex items-center gap-2 text-sm font-medium text-muted-foreground">
                    <Icon size={14} />
                    <span>{title}</span>
                    <Badge variant="secondary" className="text-xs">
                        {groupPlugins.length}
                    </Badge>
                </div>
                <div className="space-y-2">{groupPlugins.map(renderPluginCard)}</div>
            </div>
        );
    };

    if (isLoading) {
        return (
            <div className="flex items-center justify-center py-12">
                <Loader2 className="h-8 w-8 animate-spin text-muted-foreground" />
            </div>
        );
    }

    // h-full (not a 100vh-minus-magic-number calc): the settings content pane
    // owns the real chrome math. A hardcoded 180px drifted from the actual
    // header/footer heights, clipping the list mid-card and leaving a dead
    // band above the footer. No overflow-hidden here either — it clipped the
    // search input's outward focus ring at the pane edges.
    return (
        <div className="h-full flex flex-col">
            {/* Main Tabs */}
            <Tabs value={activeTab} onValueChange={v => setActiveTab(v as typeof activeTab)} className="flex-1 flex flex-col min-h-0">
                <div className="flex items-center justify-between pr-4 shrink-0">
                    <TabsList>
                        <TabsTrigger value="installed" className="flex items-center gap-1">
                            <Package size={14} />
                            {t('settings.plugins.installed', 'Installed')}
                            {plugins.length > 0 && (
                                <Badge variant="secondary" className="ml-1 text-xs">
                                    {plugins.length}
                                </Badge>
                            )}
                        </TabsTrigger>
                        <TabsTrigger value="marketplace" className="flex items-center gap-1">
                            <Store size={14} />
                            {t('settings.plugins.marketplace', 'Marketplace')}
                        </TabsTrigger>
                    </TabsList>
                    <div className="flex items-center gap-2">
                        {(availableUpdates?.length ?? 0) > 0 && (
                            <Button size="sm" variant="outline" onClick={handleUpdateAll} disabled={updatingPlugins.size > 0}>
                                {updatingPlugins.size > 0 ? <Loader2 size={14} className="mr-1 animate-spin" /> : <ArrowUpCircle size={14} className="mr-1" />}
                                {t('settings.plugins.updateAll', 'Update All')} ({availableUpdates?.length})
                            </Button>
                        )}
                        <Button size="sm" variant="default" onClick={handleOpenInstallDialog}>
                            <Plus size={14} className="mr-1" />
                            {t('settings.plugins.install', 'Install')}
                        </Button>
                        <Button size="sm" variant="outline" onClick={handleRefresh} disabled={isRefreshing}>
                            <RefreshCw size={14} className={`mr-1 ${isRefreshing ? 'animate-spin' : ''}`} />
                            {t('settings.plugins.refresh', 'Refresh')}
                        </Button>
                        <Button size="sm" variant="outline" onClick={handleOpenPluginsFolder} disabled={!pluginsPath}>
                            <FolderOpen size={14} className="mr-1" />
                            {t('settings.plugins.openFolder', 'Open Folder')}
                        </Button>
                    </div>
                </div>

                {/* Category filter */}
                {categoryOptions.length > 1 && (
                    <div className="mt-3 flex shrink-0 flex-wrap items-center gap-1.5">
                        {categoryOptions.map(cat => {
                            const isActive = categoryFilter === cat;
                            return (
                                <button
                                    key={cat}
                                    type="button"
                                    onClick={() => setCategoryFilter(cat)}
                                    className={`rounded-full border px-3 py-1 text-xs font-medium transition-colors ${
                                        isActive
                                            ? 'border-primary bg-primary/10 text-primary'
                                            : 'border-border text-muted-foreground hover:bg-muted hover:text-foreground'
                                    }`}
                                >
                                    {getCategoryLabel(cat)}
                                </button>
                            );
                        })}
                    </div>
                )}

                {/* Provider-category setup hint */}
                {categoryFilter === 'provider' && (
                    <div className="mt-3 flex shrink-0 items-start gap-2 rounded-lg border border-primary/30 bg-primary/10 px-3 py-3 text-sm text-foreground">
                        <Info className="mt-0.5 h-4 w-4 shrink-0 text-primary" />
                        <span>
                            {(() => {
                                const tmpl = t(
                                    'settings.plugins.providerSetupHint',
                                    'After installing a Provider plugin, head to the {link} to finish setting it up.'
                                );
                                const linkText = t('settings.plugins.providersPageLink', 'Providers page');
                                const idx = tmpl.indexOf('{link}');
                                if (idx === -1) return tmpl;
                                return (
                                    <>
                                        {tmpl.slice(0, idx)}
                                        <button
                                            type="button"
                                            onClick={() => window.dispatchEvent(new CustomEvent('settings:navigate', { detail: { tabId: 'providers' } }))}
                                            className="font-medium text-primary underline-offset-2 hover:underline"
                                        >
                                            {linkText}
                                        </button>
                                        {tmpl.slice(idx + '{link}'.length)}
                                    </>
                                );
                            })()}
                        </span>
                    </div>
                )}

                {/* Installed Plugins Tab */}
                <TabsContent value="installed" className="mt-4 flex-1 min-h-0 overflow-hidden">
                    {plugins.length === 0 ? (
                        <div className="text-center py-12 text-muted-foreground">
                            <Puzzle size={48} className="mx-auto mb-4 opacity-50" />
                            <p className="mb-2">{t('settings.plugins.noPluginsHint', 'No plugins installed yet')}</p>
                            <p className="text-xs mb-4">{t('settings.plugins.browseMarketplace', 'Browse the marketplace to find plugins')}</p>
                            <Button variant="outline" onClick={() => setActiveTab('marketplace')}>
                                <Store size={14} className="mr-1" />
                                {t('settings.plugins.browseMarketplaceBtn', 'Browse Marketplace')}
                            </Button>
                        </div>
                    ) : filteredInstalledCount === 0 ? (
                        <div className="text-center py-12 text-muted-foreground">
                            <Puzzle size={48} className="mx-auto mb-4 opacity-50" />
                            <p>{t('settings.plugins.noPluginsInCategory', 'No plugins in this category')}</p>
                        </div>
                    ) : (
                        <OverflowContainer className="h-full pr-4">
                            <div className="space-y-6">
                                {renderPluginGroup(t('settings.plugins.globalPlugins', 'Global Plugins'), Globe, globalPlugins)}
                                {renderPluginGroup(t('settings.plugins.localPlugins', 'Local Plugins'), Folder, localPlugins)}
                                {renderPluginGroup(t('settings.plugins.npmPlugins', 'NPM Plugins'), Package, npmPlugins)}
                                {renderPluginGroup(t('settings.plugins.marketplacePlugins', 'Marketplace Plugins'), Store, marketplacePlugins)}
                            </div>
                        </OverflowContainer>
                    )}
                </TabsContent>

                {/* Marketplace Tab */}
                <TabsContent value="marketplace" className="mt-4 flex-1 min-h-0 overflow-hidden flex flex-col">
                    {/* Install Error */}
                    {marketplaceInstallError && (
                        <div className="mb-4 p-3 bg-destructive/10 border border-destructive/20 rounded-md text-destructive text-sm flex items-start gap-2 shrink-0">
                            <AlertTriangle size={16} className="shrink-0 mt-0.5" />
                            <div className="flex-1">
                                <p>{marketplaceInstallError}</p>
                                <Button variant="link" size="sm" className="h-auto p-0 text-destructive" onClick={() => setMarketplaceInstallError(null)}>
                                    Dismiss
                                </Button>
                            </div>
                        </div>
                    )}

                    {/* Search */}
                    <div className="mb-4 shrink-0">
                        <div className="relative">
                            <Search size={16} className="absolute left-3 top-1/2 -translate-y-1/2 text-muted-foreground" />
                            <Input
                                placeholder={t('settings.plugins.searchPlugins', 'Search plugins...')}
                                value={marketplaceSearch}
                                onChange={e => setMarketplaceSearch(e.target.value)}
                                className="pl-9"
                            />
                        </div>
                    </div>

                    {isLoadingMarketplace ? (
                        <div className="flex items-center justify-center py-12">
                            <Loader2 className="h-8 w-8 animate-spin text-muted-foreground" />
                        </div>
                    ) : marketplaceError ? (
                        <div className="text-center py-12 text-muted-foreground">
                            <AlertTriangle size={48} className="mx-auto mb-4 opacity-50" />
                            <p className="mb-2">{t('settings.plugins.marketplaceError', 'Failed to load marketplace')}</p>
                            <Button variant="outline" onClick={() => mutateMarketplace()}>
                                <RefreshCw size={14} className="mr-1" />
                                {t('settings.plugins.retry', 'Retry')}
                            </Button>
                        </div>
                    ) : filteredMarketplacePlugins.length === 0 ? (
                        <div className="text-center py-12 text-muted-foreground">
                            <Package size={48} className="mx-auto mb-4 opacity-50" />
                            <p>{t('settings.plugins.noPluginsFound', 'No plugins found')}</p>
                        </div>
                    ) : (
                        <OverflowContainer className="flex-1 min-h-0 pr-4">
                            <div className="space-y-3">
                                {/* Sort: installed first, then by featured status */}
                                {[...filteredMarketplacePlugins]
                                    .sort((a, b) => {
                                        const aInstalled = installedPluginIds.has(a.id) ? 1 : 0;
                                        const bInstalled = installedPluginIds.has(b.id) ? 1 : 0;
                                        // Installed first
                                        if (aInstalled !== bInstalled) return bInstalled - aInstalled;
                                        // Then featured first
                                        const aFeatured = a.featured ? 1 : 0;
                                        const bFeatured = b.featured ? 1 : 0;
                                        return bFeatured - aFeatured;
                                    })
                                    .map(renderMarketplacePluginCard)}
                            </div>
                        </OverflowContainer>
                    )}
                </TabsContent>
            </Tabs>

            {/* Install Plugin Dialog */}
            <Dialog open={isInstallDialogOpen} onOpenChange={setIsInstallDialogOpen}>
                <DialogContent className="sm:max-w-[480px] gap-0 p-0 overflow-hidden">
                    <DialogHeader className="px-6 pt-6 pb-4">
                        <DialogTitle className="flex items-center gap-2 text-base">
                            <Download size={18} />
                            {t('settings.plugins.installPlugin', 'Install Plugin')}
                        </DialogTitle>
                        <DialogDescription className="text-sm">
                            {t('settings.plugins.installPluginDesc', 'Install a plugin from URL, NPM, or local folder')}
                        </DialogDescription>
                    </DialogHeader>

                    {/* Underline-style tabs */}
                    <div className="px-6 border-b border-border">
                        <div className="flex gap-1">
                            {[
                                { value: 'url', label: 'URL', icon: Link },
                                { value: 'npm', label: 'NPM', icon: Package },
                                { value: 'local', label: t('settings.plugins.local', 'Local'), icon: Folder },
                            ].map(tab => {
                                const Icon = tab.icon;
                                const isActive = installSource === tab.value;
                                return (
                                    <button
                                        key={tab.value}
                                        onClick={() => setInstallSource(tab.value as typeof installSource)}
                                        className={`flex items-center gap-1.5 px-3 py-2.5 text-sm font-medium transition-colors relative ${
                                            isActive ? 'text-foreground' : 'text-muted-foreground hover:text-foreground'
                                        }`}
                                    >
                                        <Icon size={14} />
                                        {tab.label}
                                        {isActive && <span className="absolute bottom-0 left-0 right-0 h-0.5 bg-primary rounded-full" />}
                                    </button>
                                );
                            })}
                        </div>
                    </div>

                    {/* Tab content */}
                    <div className="px-6 py-5">
                        {installSource === 'url' && (
                            <div className="space-y-2">
                                <Label htmlFor="url-input" className="text-sm font-medium">
                                    {t('settings.plugins.gitUrl', 'Git Repository URL')}
                                </Label>
                                <Input
                                    id="url-input"
                                    placeholder="https://github.com/user/alma-plugin"
                                    value={installInput}
                                    onChange={e => setInstallInput(e.target.value)}
                                    className="h-10"
                                />
                                <p className="text-xs text-muted-foreground">
                                    {t('settings.plugins.gitUrlHint', 'Enter a GitHub or Git repository URL containing the plugin')}
                                </p>
                            </div>
                        )}

                        {installSource === 'npm' && (
                            <div className="space-y-2">
                                <Label htmlFor="npm-input" className="text-sm font-medium">
                                    {t('settings.plugins.npmPackage', 'NPM Package Name')}
                                </Label>
                                <Input
                                    id="npm-input"
                                    placeholder="@alma/plugin-example"
                                    value={installInput}
                                    onChange={e => setInstallInput(e.target.value)}
                                    className="h-10"
                                />
                                <p className="text-xs text-muted-foreground">{t('settings.plugins.npmPackageHint', 'Enter the NPM package name to install')}</p>
                            </div>
                        )}

                        {installSource === 'local' && (
                            <div className="space-y-2">
                                <Label htmlFor="local-input" className="text-sm font-medium">
                                    {t('settings.plugins.localPath', 'Local Folder Path')}
                                </Label>
                                <div className="flex gap-2">
                                    <Input
                                        id="local-input"
                                        placeholder="/path/to/plugin"
                                        value={installInput}
                                        onChange={e => setInstallInput(e.target.value)}
                                        className="h-10 min-w-0 flex-1"
                                    />
                                    {window.selectDirectory && (
                                        <Button
                                            type="button"
                                            variant="outline"
                                            className="h-10 shrink-0"
                                            onClick={async () => {
                                                const picked = await window.selectDirectory?.();
                                                if (picked) setInstallInput(picked);
                                            }}
                                        >
                                            <FolderOpen size={14} className="mr-1.5" />
                                            {t('settings.plugins.chooseFolder', 'Choose…')}
                                        </Button>
                                    )}
                                </div>
                                <p className="text-xs text-muted-foreground">
                                    {t('settings.plugins.localPathHint', 'Choose a folder, or paste its path — it must contain the plugin’s manifest.json')}
                                </p>
                            </div>
                        )}

                        {installError && (
                            <div className="mt-4 p-3 bg-destructive/10 border border-destructive/20 rounded-md text-sm text-destructive flex items-start gap-2">
                                <AlertTriangle size={16} className="shrink-0 mt-0.5" />
                                {installError}
                            </div>
                        )}
                    </div>

                    <DialogFooter className="px-6 py-4 border-t border-border bg-muted/30">
                        <Button variant="ghost" onClick={() => setIsInstallDialogOpen(false)} disabled={isInstalling}>
                            {t('common.cancel', 'Cancel')}
                        </Button>
                        <Button onClick={handleInstall} disabled={isInstalling || !installInput.trim()}>
                            {isInstalling ? (
                                <>
                                    <Loader2 size={14} className="mr-2 animate-spin" />
                                    {t('settings.plugins.installing', 'Installing...')}
                                </>
                            ) : (
                                <>
                                    <Download size={14} className="mr-2" />
                                    {t('settings.plugins.install', 'Install')}
                                </>
                            )}
                        </Button>
                    </DialogFooter>
                </DialogContent>
            </Dialog>

            {/* Delete Confirmation Dialog */}
            <AlertDialog open={!!pluginToDelete} onOpenChange={() => setPluginToDelete(null)}>
                <AlertDialogContent>
                    <AlertDialogHeader>
                        <AlertDialogTitle>{t('settings.plugins.uninstallConfirmTitle', 'Uninstall Plugin')}</AlertDialogTitle>
                        <AlertDialogDescription>
                            {t('settings.plugins.uninstallConfirmDesc', 'Are you sure you want to uninstall "{{name}}"? This action cannot be undone.', {
                                name: pluginToDelete?.name,
                            })}
                        </AlertDialogDescription>
                    </AlertDialogHeader>
                    <AlertDialogFooter>
                        <AlertDialogCancel disabled={isDeleting}>{t('common.cancel', 'Cancel')}</AlertDialogCancel>
                        <AlertDialogAction
                            onClick={handleDelete}
                            disabled={isDeleting}
                            className="border border-destructive bg-transparent text-destructive hover:bg-destructive hover:text-white"
                        >
                            {isDeleting ? <Loader2 size={16} className="mr-2 animate-spin" /> : <Trash2 size={16} className="mr-2" />}
                            {t('common.uninstall', 'Uninstall')}
                        </AlertDialogAction>
                    </AlertDialogFooter>
                </AlertDialogContent>
            </AlertDialog>

            {/* Plugin Configuration Dialog */}
            <Dialog open={!!configPlugin} onOpenChange={open => !open && setConfigPlugin(null)}>
                <DialogContent className="sm:max-w-[500px] max-h-[80vh] overflow-hidden flex flex-col gap-0 p-0">
                    <DialogHeader className="shrink-0 p-6 pb-4">
                        <DialogTitle className="flex items-center gap-2">
                            <Settings2 size={18} />
                            {configPlugin?.manifest.contributes?.configuration?.title || configPlugin?.name}
                        </DialogTitle>
                        <DialogDescription>{t('settings.plugins.configurePluginDesc', 'Configure plugin settings')}</DialogDescription>
                    </DialogHeader>

                    <div className="mx-4 flex-1 min-h-0 overflow-y-auto pr-2">
                        <div className="space-y-1 px-2 py-1 pb-2">
                            {configPlugin?.manifest.contributes?.configuration?.properties &&
                                Object.entries(configPlugin.manifest.contributes.configuration.properties).map(([key, prop]) => {
                                    const currentValue = configValues[key] ?? prop.default;
                                    // Format label: "promptEnhancer.enabled" -> "Enabled"
                                    const labelName = key.split('.').pop() || key;
                                    const formattedLabel = labelName.charAt(0).toUpperCase() + labelName.slice(1).replace(/([A-Z])/g, ' $1');

                                    return (
                                        <div key={key} className="py-3">
                                            {prop.type === 'boolean' ? (
                                                <div className="flex items-center justify-between gap-4">
                                                    <div className="space-y-0.5">
                                                        <Label htmlFor={key} className="text-sm font-medium cursor-pointer">
                                                            {formattedLabel}
                                                        </Label>
                                                        {prop.description && <p className="text-xs text-muted-foreground">{prop.description}</p>}
                                                    </div>
                                                    <Switch
                                                        id={key}
                                                        checked={currentValue as boolean}
                                                        onCheckedChange={checked => handleConfigValueChange(key, checked)}
                                                    />
                                                </div>
                                            ) : (
                                                <div className="space-y-2">
                                                    <Label htmlFor={key} className="text-sm font-medium">
                                                        {formattedLabel}
                                                    </Label>
                                                    {prop.description && <p className="text-xs text-muted-foreground">{prop.description}</p>}

                                                    {prop.type === 'string' && prop.enum && (
                                                        <Select value={currentValue as string} onValueChange={value => handleConfigValueChange(key, value)}>
                                                            <SelectTrigger id={key} className="w-full">
                                                                <SelectValue />
                                                            </SelectTrigger>
                                                            <SelectContent>
                                                                {prop.enum.map(option => (
                                                                    <SelectItem key={option} value={option}>
                                                                        {option.charAt(0).toUpperCase() + option.slice(1)}
                                                                    </SelectItem>
                                                                ))}
                                                            </SelectContent>
                                                        </Select>
                                                    )}

                                                    {prop.type === 'string' && !prop.enum && (
                                                        <Textarea
                                                            id={key}
                                                            value={(currentValue as string) || ''}
                                                            onChange={e => handleConfigValueChange(key, e.target.value)}
                                                            placeholder={t('settings.plugins.enterValue', 'Enter value...')}
                                                            className="min-h-[80px] resize-none"
                                                        />
                                                    )}

                                                    {prop.type === 'number' && (
                                                        <NumberField
                                                            id={key}
                                                            integer={false}
                                                            value={currentValue as number | undefined}
                                                            onValueChange={v => handleConfigValueChange(key, v)}
                                                            min={prop.minimum}
                                                            max={prop.maximum}
                                                        />
                                                    )}
                                                </div>
                                            )}
                                        </div>
                                    );
                                })}
                        </div>
                    </div>

                    {configError && (
                        <div className="mx-6 p-3 bg-destructive/10 border border-destructive/20 rounded-md text-sm text-destructive">{configError}</div>
                    )}

                    <DialogFooter className="shrink-0 p-6 pt-4 border-t">
                        <Button variant="outline" onClick={() => setConfigPlugin(null)} disabled={isSavingConfig}>
                            {t('common.cancel', 'Cancel')}
                        </Button>
                        <Button onClick={handleSaveConfiguration} disabled={isSavingConfig}>
                            {isSavingConfig ? (
                                <>
                                    <Loader2 size={14} className="mr-2 animate-spin" />
                                    {t('common.saving', 'Saving...')}
                                </>
                            ) : (
                                t('common.save', 'Save')
                            )}
                        </Button>
                    </DialogFooter>
                </DialogContent>
            </Dialog>
        </div>
    );
}
