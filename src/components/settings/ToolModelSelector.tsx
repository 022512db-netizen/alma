import { useState, useMemo, useRef, useEffect } from 'react';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import { useProviders, useI18n, useToolModel } from '@/hooks';
import { AlertCircle, Settings, ChevronDown, Check, Search, Loader2 } from 'lucide-react';
import { cn } from '@/lib/utils';
import { apiClient, ModelWithCapabilities } from '@/services';

interface ToolModelSelectorProps {
    value?: string;
    onChange: (value: string | undefined) => void;
    placeholder?: string;
    showProviderGuide?: boolean;
    onNavigateToProviders?: () => void;
}

interface ModelOption {
    providerId: string;
    providerName: string;
    modelId: string;
    value: string; // providerId:modelId
}

export function ToolModelSelector({ value, onChange, placeholder, showProviderGuide = true, onNavigateToProviders }: ToolModelSelectorProps) {
    const { t } = useI18n();
    const { providers, isLoading: isProvidersLoading } = useProviders();
    const { toolModel: autoDetectedModel, isLoading: isToolModelLoading } = useToolModel();

    const [isOpen, setIsOpen] = useState(false);
    const [search, setSearch] = useState('');
    const [allProviderModels, setAllProviderModels] = useState<Record<string, ModelWithCapabilities[]>>({});
    const [isLoadingModels, setIsLoadingModels] = useState(false);
    const containerRef = useRef<HTMLDivElement>(null);

    const hasConfiguredProviders = useMemo(() => {
        return providers.some(p => p.enabled && p.apiKey);
    }, [providers]);

    // Fetch all available models for each enabled provider
    useEffect(() => {
        const enabledProviders = providers.filter(p => p.enabled && p.apiKey);
        if (enabledProviders.length === 0) {
            setAllProviderModels({});
            return;
        }

        setIsLoadingModels(true);
        Promise.all(
            enabledProviders.map(async provider => {
                try {
                    const resp = await apiClient.getProviderModels(provider.id);
                    return { providerId: provider.id, providerName: provider.name, models: resp.models || [] };
                } catch {
                    // Fallback to stored models if API fails
                    return {
                        providerId: provider.id,
                        providerName: provider.name,
                        models: provider.models.map(m => ({ id: m.id, name: m.name, capabilities: m.capabilities || {} })) as ModelWithCapabilities[],
                    };
                }
            })
        ).then(results => {
            const modelsMap: Record<string, ModelWithCapabilities[]> = {};
            for (const result of results) {
                modelsMap[result.providerId] = result.models;
            }
            setAllProviderModels(modelsMap);
            setIsLoadingModels(false);
        });
    }, [providers]);

    // Get effective value (user selection or auto-detected)
    const effectiveValue = value || autoDetectedModel;

    // Build all model options from enabled providers' all available models
    const allModels = useMemo(() => {
        const models: ModelOption[] = [];
        for (const provider of providers) {
            if (!provider.enabled || !provider.apiKey) continue;
            const providerModels = allProviderModels[provider.id] || [];
            for (const model of providerModels) {
                models.push({
                    providerId: provider.id,
                    providerName: provider.name,
                    modelId: model.id,
                    value: `${provider.id}:${model.id}`,
                });
            }
        }
        return models;
    }, [providers, allProviderModels]);

    // Filter models by search
    const filteredModels = useMemo(() => {
        if (!search.trim()) return allModels;
        const searchLower = search.toLowerCase();
        return allModels.filter(m => m.modelId.toLowerCase().includes(searchLower) || m.providerName.toLowerCase().includes(searchLower));
    }, [allModels, search]);

    // Group filtered models by provider
    const groupedModels = useMemo(() => {
        const groups: Record<string, ModelOption[]> = {};
        for (const model of filteredModels) {
            if (!groups[model.providerName]) {
                groups[model.providerName] = [];
            }
            groups[model.providerName].push(model);
        }
        return groups;
    }, [filteredModels]);

    // Get display text for current value
    const displayText = useMemo(() => {
        if (!effectiveValue) return null;
        const model = allModels.find(m => m.value === effectiveValue);
        if (model) return model.modelId;
        // If not found in current models, just show the model ID part
        return effectiveValue.split(':')[1] || effectiveValue;
    }, [effectiveValue, allModels]);

    // Close dropdown when clicking outside
    useEffect(() => {
        const handleClickOutside = (event: MouseEvent) => {
            if (containerRef.current && !containerRef.current.contains(event.target as Node)) {
                setIsOpen(false);
            }
        };
        document.addEventListener('mousedown', handleClickOutside);
        return () => document.removeEventListener('mousedown', handleClickOutside);
    }, []);

    const isLoading = isProvidersLoading || isToolModelLoading || isLoadingModels;

    // If no providers configured, show guidance (but only after loading is complete)
    if (!isLoading && !hasConfiguredProviders && showProviderGuide) {
        return (
            <div className="flex items-start gap-3 p-4 rounded-lg border border-primary/20 bg-primary/5">
                <AlertCircle className="h-5 w-5 text-primary mt-0.5 shrink-0" />
                <div className="flex-1 min-w-0">
                    <p className="text-sm font-medium text-foreground">{t('settings.toolModel.noProviders')}</p>
                    <p className="text-xs text-muted-foreground mt-1">{t('settings.toolModel.noProvidersDesc')}</p>
                    {onNavigateToProviders && (
                        <Button variant="outline" size="sm" className="mt-3 border-primary/30 text-primary hover:bg-primary/10" onClick={onNavigateToProviders}>
                            <Settings className="h-4 w-4 mr-2" />
                            {t('settings.toolModel.configureProviders')}
                        </Button>
                    )}
                </div>
            </div>
        );
    }

    return (
        <div className="space-y-2">
            <div ref={containerRef} className="relative">
                <Button
                    variant="outline"
                    role="combobox"
                    aria-expanded={isOpen}
                    className="w-full justify-between font-normal"
                    onClick={() => setIsOpen(!isOpen)}
                    disabled={isLoading}
                >
                    <span className="flex items-center gap-2 truncate">
                        {isLoading ? (
                            <>
                                <Loader2 className="h-4 w-4 animate-spin" />
                                <span className="text-muted-foreground">{t('common.loading')}</span>
                            </>
                        ) : displayText ? (
                            <>
                                <span className="truncate font-mono text-sm">{displayText}</span>
                                {!value && autoDetectedModel && (
                                    <span className="text-xs text-muted-foreground shrink-0">({t('settings.toolModel.autoDetected')})</span>
                                )}
                            </>
                        ) : (
                            <span className="text-muted-foreground">{placeholder || t('settings.toolModel.selectModel')}</span>
                        )}
                    </span>
                    {!isLoading && <ChevronDown className="ml-2 h-4 w-4 shrink-0 opacity-50" />}
                </Button>

                {isOpen && (
                    <div className="absolute z-50 mt-1 w-full rounded-md border bg-popover shadow-lg">
                        <div className="p-3 border-b">
                            <div className="relative">
                                <Search className="absolute left-2 top-1/2 h-3.5 w-3.5 -translate-y-1/2 text-muted-foreground" />
                                <Input
                                    placeholder={t('settings.toolModel.searchModels')}
                                    value={search}
                                    onChange={e => setSearch(e.target.value)}
                                    className="pl-7 h-6 py-0.5 text-sm"
                                    autoFocus
                                />
                            </div>
                        </div>
                        <div className="max-h-[300px] overflow-y-auto">
                            <div className="p-1">
                                {Object.keys(groupedModels).length === 0 ? (
                                    <div className="py-6 text-center text-sm text-muted-foreground">
                                        {search ? t('settings.toolModel.noResults') : t('settings.toolModel.noModels')}
                                    </div>
                                ) : (
                                    Object.entries(groupedModels).map(([providerName, models]) => (
                                        <div key={providerName}>
                                            <div className="px-2 py-1.5 text-xs font-semibold text-muted-foreground">{providerName}</div>
                                            {models.map(model => {
                                                const isSelected = effectiveValue === model.value;
                                                const isAutoDetected = autoDetectedModel === model.value;
                                                return (
                                                    <button
                                                        key={model.value}
                                                        className={cn(
                                                            'relative flex w-full cursor-pointer select-none items-center rounded-sm py-1.5 pr-8 pl-2 text-sm outline-none transition-colors',
                                                            'hover:bg-primary/15 dark:hover:bg-primary/25',
                                                            isSelected && 'bg-primary/20 dark:bg-primary/30'
                                                        )}
                                                        onClick={() => {
                                                            onChange(model.value);
                                                            setIsOpen(false);
                                                            setSearch('');
                                                        }}
                                                    >
                                                        <span className="absolute right-2 flex size-3.5 items-center justify-center">
                                                            <Check className={cn('h-4 w-4', isSelected ? 'opacity-100' : 'opacity-0')} />
                                                        </span>
                                                        <span className="font-mono text-sm">{model.modelId}</span>
                                                        {isAutoDetected && !value && (
                                                            <span className="ml-2 text-xs text-primary">({t('settings.toolModel.recommended')})</span>
                                                        )}
                                                    </button>
                                                );
                                            })}
                                        </div>
                                    ))
                                )}
                            </div>
                        </div>
                    </div>
                )}
            </div>
            {!value && autoDetectedModel && <p className="text-xs text-muted-foreground">{t('settings.toolModel.autoDetectedDesc')}</p>}
        </div>
    );
}
