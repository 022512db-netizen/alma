import { useState, useEffect, useCallback } from 'react';
import { Card } from '@/components/ui/card';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import { Switch } from '@/components/ui/switch';
import { Badge } from '@/components/ui/badge';
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs';
import { Dialog, DialogContent, DialogHeader, DialogTitle, DialogFooter } from '@/components/ui/dialog';
import { apiClient, ProviderConfig, ProviderModel } from '@/services';
import { useI18n } from '@/hooks';
import { useProvidersWithSync } from '@/hooks/useProvidersWithSync';
import { Search, Trash2, RefreshCw, Eye, EyeOff, Edit, ChevronDown, ChevronUp } from 'lucide-react';

interface ProviderWithModels extends ProviderConfig {
    availableModels: string[];
    isLoadingModels: boolean;
    modelsError?: string;
}

const PREDEFINED_PROVIDERS = [
    {
        id: 'openai',
        name: 'OpenAI',
        type: 'openai' as const,
        description: 'OpenAI GPT models including GPT-4 and GPT-3.5',
        baseURL: 'https://api.openai.com/v1',
        models: ['gpt-4o', 'gpt-4o-mini', 'gpt-4-turbo', 'gpt-3.5-turbo'],
    },
    {
        id: 'anthropic',
        name: 'Anthropic',
        type: 'anthropic' as const,
        description: 'Claude models from Anthropic',
        baseURL: '',
        models: ['claude-3-5-sonnet-20241022', 'claude-3-7-sonnet-20250219', 'claude-3-5-haiku-20241022', 'claude-3-7-sonnet-latest'],
    },
    {
        id: 'gemini',
        name: 'Google Gemini',
        type: 'google' as const,
        description: 'Google Gemini AI models',
        baseURL: '',
        models: ['gemini-1.5-pro', 'gemini-1.5-flash', 'gemini-1.0-pro'],
    },
    {
        id: 'openrouter',
        name: 'OpenRouter',
        type: 'openrouter' as const,
        description: 'Access hundreds of AI models through OpenRouter unified API',
        baseURL: 'https://openrouter.ai/api/v1',
        models: ['openai/gpt-4o', 'openai/gpt-4o-mini', 'anthropic/claude-3.5-sonnet', 'google/gemini-pro-1.5', 'meta-llama/llama-3.2-90b-instruct'],
    },
] as const;

export function NewProvidersSettings() {
    const { t } = useI18n();
    const { providers: rawProviders } = useProvidersWithSync();
    const [providers, setProviders] = useState<ProviderWithModels[]>([]);
    const [activeTab, setActiveTab] = useState('openai');
    const [showCustomDialog, setShowCustomDialog] = useState(false);
    const [customProvider, setCustomProvider] = useState({ name: '', baseURL: '', apiKey: '' });
    const [searchQuery, setSearchQuery] = useState('');

    // Define loadProviderModels before using it in useEffect
    const loadProviderModels = useCallback(async (providerId: string) => {
        setProviders(prev => prev.map(p => (p.id === providerId ? { ...p, isLoadingModels: true, modelsError: undefined } : p)));

        try {
            const response = await apiClient.getProviderModels(providerId);
            const availableModels = response.data;

            setProviders(prev =>
                prev.map(p =>
                    p.id === providerId
                        ? {
                              ...p,
                              availableModels,
                              isLoadingModels: false,
                              modelsError: undefined,
                          }
                        : p
                )
            );
        } catch (error) {
            console.error('Failed to load models:', error);
            setProviders(prev =>
                prev.map(p =>
                    p.id === providerId
                        ? {
                              ...p,
                              isLoadingModels: false,
                              modelsError: error instanceof Error ? error.message : 'Failed to load models',
                          }
                        : p
                )
            );
        }
    }, []);

    // Transform raw providers to include model data
    useEffect(() => {
        const missingAvailabelModelsProviders: ProviderConfig[] = [];
        setProviders(prevTransformedProviders => {
            const transformedProviders = rawProviders.map(provider => {
                const transformed = prevTransformedProviders.find(p => p.id === provider.id);
                if (!transformed) {
                    missingAvailabelModelsProviders.push(provider);
                }
                return {
                    ...provider,
                    models: provider.models || [],
                    availableModels: transformed?.availableModels || [],
                    isLoadingModels: false,
                };
            });
            return transformedProviders;
        });

        // Auto-load models for providers that have API keys and are enabled
        missingAvailabelModelsProviders.forEach(provider => {
            if (provider.apiKey && provider.enabled) {
                loadProviderModels(provider.id);
            }
        });
    }, [rawProviders, loadProviderModels]);

    // Auto-refresh models when switching to a provider tab
    useEffect(() => {
        const predefinedProvider = PREDEFINED_PROVIDERS.find(p => p.id === activeTab);
        if (predefinedProvider) {
            const provider = providers.find(p => p.type === predefinedProvider.type && (!p.baseURL || p.baseURL === predefinedProvider.baseURL));
            if (provider && provider.apiKey && provider.enabled && !provider.isLoadingModels) {
                // Only refresh if we don't have models or if the models might be stale
                if (provider.availableModels.length === 0) {
                    loadProviderModels(provider.id);
                }
            }
        }
    }, [activeTab, providers, loadProviderModels]);

    const getProviderForPredefined = (predefinedProvider: (typeof PREDEFINED_PROVIDERS)[number]) => {
        return providers.find(p => p.type === predefinedProvider.type && (!p.baseURL || p.baseURL === predefinedProvider.baseURL));
    };

    const handleProviderToggle = async (providerId: string, enabled: boolean) => {
        try {
            await apiClient.updateProvider(providerId, { enabled });
            // Auto-load models when provider is enabled
            if (enabled) {
                const provider = providers.find(p => p.id === providerId);
                if (provider && provider.apiKey) {
                    await loadProviderModels(providerId);
                }
            }
        } catch (error) {
            console.error('Failed to toggle provider:', error);
        }
    };

    const handleApiKeyChange = async (providerId: string, apiKey: string) => {
        try {
            await apiClient.updateProvider(providerId, { apiKey });
            // Auto-load models after API key change if provider is enabled
            if (apiKey.trim()) {
                const provider = providers.find(p => p.id === providerId);
                if (provider && provider.enabled) {
                    await loadProviderModels(providerId);
                }
            }
        } catch (error) {
            console.error('Failed to update API key:', error);
        }
    };

    const handleBaseURLChange = async (providerId: string, baseURL: string) => {
        try {
            await apiClient.updateProvider(providerId, { baseURL: baseURL || undefined });
            // Refresh models after base URL change
            await loadProviderModels(providerId);
        } catch (error) {
            console.error('Failed to update base URL:', error);
        }
    };

    const handleProviderNameChange = async (providerId: string, name: string) => {
        try {
            await apiClient.updateProvider(providerId, { name });
        } catch (error) {
            console.error('Failed to update provider name:', error);
        }
    };

    const handleModelToggle = async (providerId: string, modelId: string, enabled: boolean) => {
        // Update local state immediately for responsive UI
        let updatedModels: { id: string; name: string }[] = [];
        setProviders(prev =>
            prev.map(p => {
                if (p.id === providerId) {
                    updatedModels = enabled ? [...p.models, { id: modelId, name: modelId }] : p.models.filter(m => m.id !== modelId);
                    return { ...p, models: updatedModels };
                }
                return p;
            })
        );

        // Save to backend
        try {
            await apiClient.updateProviderModels(providerId, updatedModels);
        } catch (error) {
            console.error('Failed to update provider models:', error);
            // Revert local state on error
            setProviders(prev =>
                prev.map(p => {
                    if (p.id === providerId) {
                        const revertedModels = enabled ? p.models.filter(m => m.id !== modelId) : [...p.models, { id: modelId, name: modelId }];
                        return { ...p, models: revertedModels };
                    }
                    return p;
                })
            );
        }
    };

    const createPredefinedProvider = async (predefinedProvider: {
        name: string;
        type: 'openai' | 'anthropic' | 'google' | 'openrouter' | 'custom';
        baseURL: string;
    }) => {
        try {
            await apiClient.createProvider({
                name: predefinedProvider.name,
                type: predefinedProvider.type,
                apiKey: '',
                baseURL: predefinedProvider.baseURL || undefined,
                models: [],
                enabled: false, // Start disabled until API key is provided
            });
        } catch (error) {
            console.error('Failed to create provider:', error);
        }
    };

    const createCustomProvider = async () => {
        if (!customProvider.name.trim() || !customProvider.baseURL.trim() || !customProvider.apiKey.trim()) {
            return;
        }

        try {
            await apiClient.createProvider({
                name: customProvider.name.trim(),
                type: 'custom',
                apiKey: customProvider.apiKey.trim(),
                baseURL: customProvider.baseURL.trim(),
                models: [],
                enabled: true,
            });
            setCustomProvider({ name: '', baseURL: '', apiKey: '' });
            setShowCustomDialog(false);
        } catch (error) {
            console.error('Failed to create custom provider:', error);
        }
    };

    const deleteProvider = async (providerId: string) => {
        if (!confirm(t('settings.providers.deleteProviderConfirm'))) return;

        try {
            await apiClient.deleteProvider(providerId);
        } catch (error) {
            console.error('Failed to delete provider:', error);
        }
    };

    const filteredModels = (availableModels: string[], enabledModels: ProviderModel[]) => {
        const filtered = availableModels.filter(model => model.toLowerCase().includes(searchQuery.toLowerCase()));

        // Sort models: enabled models first, then disabled models
        return filtered.sort((a, b) => {
            const aEnabled = enabledModels.some(m => m.id === a);
            const bEnabled = enabledModels.some(m => m.id === b);

            if (aEnabled && !bEnabled) return -1;
            if (!aEnabled && bEnabled) return 1;
            return a.localeCompare(b); // Alphabetical order within same group
        });
    };

    const [showApiKey, setShowApiKey] = useState<Record<string, boolean>>({});
    const [expandedCustomProviders, setExpandedCustomProviders] = useState<Record<string, boolean>>({});

    const customProvidersList = providers.filter(p => p.type === 'custom');
    const customActiveProviders = customProvidersList.filter(p => p.enabled).length;

    const getProviderStatusMeta = (provider?: ProviderWithModels) => {
        if (!provider) {
            return { label: 'Not configured', dotClass: 'bg-gray-400' };
        }
        if (provider.enabled) {
            return { label: 'Active', dotClass: 'bg-emerald-500' };
        }
        return { label: 'Disabled', dotClass: 'bg-gray-500' };
    };

    const customStatusMeta = customProvidersList.length
        ? {
              label: `${customActiveProviders}/${customProvidersList.length} active`,
              dotClass: customActiveProviders > 0 ? 'bg-emerald-500' : 'bg-gray-500',
          }
        : { label: 'No providers', dotClass: 'bg-gray-400' };

    const toggleApiKeyVisibility = (providerId: string) => {
        setShowApiKey(prev => ({ ...prev, [providerId]: !prev[providerId] }));
    };

    const toggleCustomProviderExpansion = (providerId: string) => {
        setExpandedCustomProviders(prev => ({ ...prev, [providerId]: !prev[providerId] }));
    };

    return (
        <div className="flex h-full min-h-0 flex-col">
            <div className="mb-6 flex flex-shrink-0 items-center justify-between">
                <h2 className="text-2xl font-semibold">AI Providers</h2>
                <Button onClick={() => setShowCustomDialog(true)}>Add Custom Provider</Button>
            </div>

            <div className="flex-1 min-h-0">
                <Tabs value={activeTab} orientation="vertical" onValueChange={setActiveTab} className="flex h-full min-h-0 flex-col gap-6 lg:flex-row">
                    <TabsList className="flex w-full min-h-0 flex-col gap-2 rounded-xl border bg-muted p-2 shadow-sm lg:h-full lg:w-64 lg:flex-shrink-0 lg:self-stretch lg:overflow-y-auto">
                        {PREDEFINED_PROVIDERS.map(provider => {
                            const providerInstance = getProviderForPredefined(provider);
                            const statusMeta = getProviderStatusMeta(providerInstance);

                            return (
                                <TabsTrigger
                                    key={provider.id}
                                    value={provider.id}
                                    className="w-full justify-between rounded-lg border bg-background px-3 py-3 text-left data-[state=active]:border-primary data-[state=active]:bg-primary/5"
                                >
                                    <span className="text-sm font-semibold">{provider.name}</span>
                                    <span className={`h-2.5 w-2.5 rounded-full ${statusMeta.dotClass}`} />
                                </TabsTrigger>
                            );
                        })}
                        <TabsTrigger
                            value="custom"
                            className="w-full justify-between rounded-lg border bg-background px-3 py-3 text-left data-[state=active]:border-primary data-[state=active]:bg-primary/5"
                        >
                            <span className="text-sm font-semibold">Custom</span>
                            <span className={`h-2.5 w-2.5 rounded-full ${customStatusMeta.dotClass}`} />
                        </TabsTrigger>
                    </TabsList>

                    {PREDEFINED_PROVIDERS.map(predefinedProvider => {
                        const provider = getProviderForPredefined(predefinedProvider);

                        return (
                            <TabsContent key={predefinedProvider.id} value={predefinedProvider.id} className="h-full min-h-0 lg:mt-0">
                                <Card className="flex h-full flex-col p-6">
                                    <div className="mb-4 flex items-center justify-between">
                                        <div>
                                            <h3 className="flex items-center gap-2 text-lg font-medium">
                                                {predefinedProvider.name}
                                                <Badge variant={provider?.enabled ? 'default' : 'secondary'}>{provider?.enabled ? 'Active' : 'Inactive'}</Badge>
                                            </h3>
                                            <p className="mt-1 text-sm text-gray-600">{predefinedProvider.description}</p>
                                        </div>
                                        <div className="flex items-center gap-2">
                                            {!provider ? (
                                                <Button onClick={() => createPredefinedProvider(predefinedProvider)}>Enable Provider</Button>
                                            ) : (
                                                <Switch checked={provider.enabled} onCheckedChange={enabled => handleProviderToggle(provider.id, enabled)} />
                                            )}
                                        </div>
                                    </div>

                                    {provider && (
                                        <div className="flex-1 overflow-hidden">
                                            <div className="space-y-4 overflow-y-auto pb-3 pr-3">
                                                <div>
                                                    <label className="block text-sm font-medium mb-2">API Key</label>
                                                    <div className="flex items-center gap-2">
                                                        <Input
                                                            type={showApiKey[provider.id] ? 'text' : 'password'}
                                                            value={provider.apiKey}
                                                            onChange={e => handleApiKeyChange(provider.id, e.target.value)}
                                                            placeholder="Enter your API key"
                                                            className="flex-1"
                                                        />
                                                        <Button variant="outline" size="sm" onClick={() => toggleApiKeyVisibility(provider.id)}>
                                                            {showApiKey[provider.id] ? <EyeOff className="h-4 w-4" /> : <Eye className="h-4 w-4" />}
                                                        </Button>
                                                    </div>
                                                </div>

                                                {predefinedProvider.type === 'openai' && (
                                                    <div>
                                                        <label className="block text-sm font-medium mb-2">Base URL (Optional)</label>
                                                        <Input
                                                            value={provider.baseURL || ''}
                                                            onChange={e => handleBaseURLChange(provider.id, e.target.value)}
                                                            placeholder="https://api.openai.com/v1"
                                                        />
                                                        <p className="text-xs text-gray-500 mt-1">Leave empty to use the default OpenAI API endpoint</p>
                                                    </div>
                                                )}

                                                {provider.apiKey && (
                                                    <div>
                                                        <div className="flex items-center justify-between mb-3">
                                                            <label className="block text-sm font-medium">Models</label>
                                                            <Button
                                                                variant="outline"
                                                                size="sm"
                                                                onClick={() => loadProviderModels(provider.id)}
                                                                disabled={provider.isLoadingModels}
                                                            >
                                                                <RefreshCw className={`h-4 w-4 ${provider.isLoadingModels ? 'animate-spin' : ''}`} />
                                                                Refresh
                                                            </Button>
                                                        </div>

                                                        <div className="mb-3">
                                                            <div className="relative">
                                                                <Search className="absolute left-3 top-2.5 h-4 w-4 text-gray-400" />
                                                                <Input
                                                                    placeholder="Search models..."
                                                                    value={searchQuery}
                                                                    onChange={e => setSearchQuery(e.target.value)}
                                                                    className="pl-10"
                                                                />
                                                            </div>
                                                        </div>

                                                        {provider.isLoadingModels && (
                                                            <div className="flex items-center justify-center py-8">
                                                                <RefreshCw className="h-6 w-6 animate-spin text-gray-400" />
                                                                <span className="ml-2 text-gray-600">Loading models...</span>
                                                            </div>
                                                        )}

                                                        {provider.modelsError && <div className="text-red-600 text-sm py-4">Error: {provider.modelsError}</div>}

                                                        {!provider.isLoadingModels && provider.availableModels.length > 0 && (
                                                            <div className="space-y-2 max-h-60 overflow-y-auto">
                                                                <p className="text-xs text-gray-500">
                                                                    Showing {filteredModels(provider.availableModels, provider.models).length} of{' '}
                                                                    {provider.availableModels.length} models (enabled models shown first)
                                                                </p>
                                                                {filteredModels(provider.availableModels, provider.models).map(model => {
                                                                    const isEnabled = provider.models.some(m => m.id === model);
                                                                    return (
                                                                        <div key={model} className="flex items-center justify-between p-2 border rounded">
                                                                            <span className="text-sm font-mono">{model}</span>
                                                                            <Switch
                                                                                checked={isEnabled}
                                                                                onCheckedChange={enabled => handleModelToggle(provider.id, model, enabled)}
                                                                            />
                                                                        </div>
                                                                    );
                                                                })}
                                                            </div>
                                                        )}

                                                        {!provider.isLoadingModels && provider.availableModels.length === 0 && !provider.modelsError && (
                                                            <div className="text-center py-8 text-gray-500">
                                                                <p>No models available</p>
                                                                <p className="text-xs mt-1">Please check your API key and try refreshing</p>
                                                            </div>
                                                        )}
                                                    </div>
                                                )}
                                            </div>
                                        </div>
                                    )}
                                </Card>
                            </TabsContent>
                        );
                    })}

                    <TabsContent value="custom" className="h-full min-h-0 lg:mt-0">
                        <div className="flex h-full flex-col gap-6 overflow-hidden">
                            <div className="py-8 text-center">
                                <h3 className="mb-2 text-lg font-medium">Custom OpenAI-Compatible Providers</h3>
                                <p className="mb-4 text-gray-600">Add your own OpenAI-compatible API endpoints</p>
                                <Button onClick={() => setShowCustomDialog(true)}>Add Custom Provider</Button>
                            </div>

                            {customProvidersList.length > 0 && (
                                <div className="flex-1 space-y-4 overflow-y-auto pr-3">
                                    {customProvidersList.map(provider => {
                                        const isExpanded = expandedCustomProviders[provider.id];
                                        return (
                                            <Card key={provider.id} className="p-4">
                                                <div className="flex items-center justify-between">
                                                    <div className="flex-1">
                                                        <div className="flex items-center gap-2 mb-1">
                                                            <h4 className="font-medium">{provider.name}</h4>
                                                            <Badge variant={provider.enabled ? 'default' : 'secondary'}>
                                                                {provider.enabled ? 'Active' : 'Inactive'}
                                                            </Badge>
                                                        </div>
                                                        <p className="text-sm text-gray-600">{provider.baseURL}</p>
                                                        <p className="text-xs text-gray-500 mt-1">{provider.models.length} models configured</p>
                                                    </div>
                                                    <div className="flex items-center gap-2">
                                                        <Button variant="outline" size="sm" onClick={() => toggleCustomProviderExpansion(provider.id)}>
                                                            <Edit className="h-4 w-4 mr-1" />
                                                            Edit
                                                            {isExpanded ? <ChevronUp className="h-4 w-4 ml-1" /> : <ChevronDown className="h-4 w-4 ml-1" />}
                                                        </Button>
                                                        <Switch
                                                            checked={provider.enabled}
                                                            onCheckedChange={enabled => handleProviderToggle(provider.id, enabled)}
                                                        />
                                                        <Button
                                                            variant="outline"
                                                            size="sm"
                                                            onClick={() => deleteProvider(provider.id)}
                                                            className="text-red-600 hover:text-red-700"
                                                        >
                                                            <Trash2 className="h-4 w-4" />
                                                        </Button>
                                                    </div>
                                                </div>

                                                {isExpanded && (
                                                    <div className="space-y-4 mt-4 pt-4 border-t">
                                                        <div>
                                                            <label className="block text-sm font-medium mb-2">Provider Name</label>
                                                            <Input
                                                                value={provider.name}
                                                                onChange={e => handleProviderNameChange(provider.id, e.target.value)}
                                                                placeholder="Provider name"
                                                            />
                                                        </div>

                                                        <div>
                                                            <label className="block text-sm font-medium mb-2">Base URL</label>
                                                            <Input
                                                                value={provider.baseURL || ''}
                                                                onChange={e => handleBaseURLChange(provider.id, e.target.value)}
                                                                placeholder="https://api.example.com/v1"
                                                            />
                                                        </div>

                                                        <div>
                                                            <label className="block text-sm font-medium mb-2">API Key</label>
                                                            <div className="flex items-center gap-2">
                                                                <Input
                                                                    type={showApiKey[provider.id] ? 'text' : 'password'}
                                                                    value={provider.apiKey}
                                                                    onChange={e => handleApiKeyChange(provider.id, e.target.value)}
                                                                    placeholder="Enter your API key"
                                                                    className="flex-1"
                                                                />
                                                                <Button variant="outline" size="sm" onClick={() => toggleApiKeyVisibility(provider.id)}>
                                                                    {showApiKey[provider.id] ? <EyeOff className="h-4 w-4" /> : <Eye className="h-4 w-4" />}
                                                                </Button>
                                                            </div>
                                                        </div>

                                                        {provider.apiKey && (
                                                            <div>
                                                                <div className="flex items-center justify-between mb-3">
                                                                    <label className="block text-sm font-medium">Models</label>
                                                                    <Button
                                                                        variant="outline"
                                                                        size="sm"
                                                                        onClick={() => loadProviderModels(provider.id)}
                                                                        disabled={provider.isLoadingModels}
                                                                    >
                                                                        <RefreshCw className={`h-4 w-4 ${provider.isLoadingModels ? 'animate-spin' : ''}`} />
                                                                        Refresh
                                                                    </Button>
                                                                </div>

                                                                <div className="mb-3">
                                                                    <div className="relative">
                                                                        <Search className="absolute left-3 top-2.5 h-4 w-4 text-gray-400" />
                                                                        <Input
                                                                            placeholder="Search models..."
                                                                            value={searchQuery}
                                                                            onChange={e => setSearchQuery(e.target.value)}
                                                                            className="pl-10"
                                                                        />
                                                                    </div>
                                                                </div>

                                                                {provider.isLoadingModels && (
                                                                    <div className="flex items-center justify-center py-8">
                                                                        <RefreshCw className="h-6 w-6 animate-spin text-gray-400" />
                                                                        <span className="ml-2 text-gray-600">Loading models...</span>
                                                                    </div>
                                                                )}

                                                                {provider.modelsError && (
                                                                    <div className="text-red-600 text-sm py-4">Error: {provider.modelsError}</div>
                                                                )}

                                                                {!provider.isLoadingModels && provider.availableModels.length > 0 && (
                                                                    <div className="space-y-2 max-h-60 overflow-y-auto">
                                                                        <p className="text-xs text-gray-500">
                                                                            Showing {filteredModels(provider.availableModels, provider.models).length} of{' '}
                                                                            {provider.availableModels.length} models (enabled models shown first)
                                                                        </p>
                                                                        {filteredModels(provider.availableModels, provider.models).map(model => {
                                                                            const isEnabled = provider.models.some(m => m.id === model);
                                                                            return (
                                                                                <div
                                                                                    key={model}
                                                                                    className="flex items-center justify-between p-2 border rounded"
                                                                                >
                                                                                    <span className="text-sm font-mono">{model}</span>
                                                                                    <Switch
                                                                                        checked={isEnabled}
                                                                                        onCheckedChange={enabled =>
                                                                                            handleModelToggle(provider.id, model, enabled)
                                                                                        }
                                                                                    />
                                                                                </div>
                                                                            );
                                                                        })}
                                                                    </div>
                                                                )}

                                                                {!provider.isLoadingModels &&
                                                                    provider.availableModels.length === 0 &&
                                                                    !provider.modelsError && (
                                                                        <div className="text-center py-8 text-gray-500">
                                                                            <p>No models available</p>
                                                                            <p className="text-xs mt-1">Please check your API key and try refreshing</p>
                                                                        </div>
                                                                    )}
                                                            </div>
                                                        )}
                                                    </div>
                                                )}
                                            </Card>
                                        );
                                    })}
                                </div>
                            )}
                        </div>
                    </TabsContent>
                </Tabs>
            </div>

            {/* Custom Provider Dialog */}
            <Dialog open={showCustomDialog} onOpenChange={setShowCustomDialog}>
                <DialogContent>
                    <DialogHeader>
                        <DialogTitle>Add Custom Provider</DialogTitle>
                    </DialogHeader>
                    <div className="space-y-4 px-6 pb-6">
                        <div>
                            <label className="block text-sm font-medium mb-2">Provider Name</label>
                            <Input
                                value={customProvider.name}
                                onChange={e => setCustomProvider(prev => ({ ...prev, name: e.target.value }))}
                                placeholder="My Custom Provider"
                            />
                        </div>
                        <div>
                            <label className="block text-sm font-medium mb-2">Base URL</label>
                            <Input
                                value={customProvider.baseURL}
                                onChange={e => setCustomProvider(prev => ({ ...prev, baseURL: e.target.value }))}
                                placeholder="https://api.example.com/v1"
                            />
                        </div>
                        <div>
                            <label className="block text-sm font-medium mb-2">API Key</label>
                            <Input
                                type="password"
                                value={customProvider.apiKey}
                                onChange={e => setCustomProvider(prev => ({ ...prev, apiKey: e.target.value }))}
                                placeholder="your-api-key"
                            />
                        </div>
                    </div>
                    <DialogFooter>
                        <Button variant="outline" onClick={() => setShowCustomDialog(false)}>
                            Cancel
                        </Button>
                        <Button
                            onClick={createCustomProvider}
                            disabled={!customProvider.name.trim() || !customProvider.baseURL.trim() || !customProvider.apiKey.trim()}
                        >
                            Add Provider
                        </Button>
                    </DialogFooter>
                </DialogContent>
            </Dialog>
        </div>
    );
}
