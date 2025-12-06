import { useState, useMemo, useEffect } from 'react';
import { Button } from '@/components/ui/button';
import { Command, CommandEmpty, CommandGroup, CommandInput, CommandItem, CommandList } from '@/components/ui/command';
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover';
import { useProviders, useI18n, useToolModel } from '@/hooks';
import { AlertCircle, Settings, ChevronDown, Check, Loader2 } from 'lucide-react';
import { cn } from '@/lib/utils';
import { apiClient, ModelWithCapabilities, ProviderConfig } from '@/services';

type ProviderType = ProviderConfig['type'];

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
    providerType: ProviderType;
    modelId: string;
    value: string; // providerId:modelId
}

// Get provider logo URL from models.dev
const getProviderLogoUrl = (providerType?: ProviderType): string | null => {
    if (!providerType) return null;
    const logoMap: Record<ProviderType, string> = {
        openai: 'openai',
        anthropic: 'anthropic',
        google: 'google',
        openrouter: 'openrouter',
        deepseek: 'deepseek',
        custom: 'custom',
    };
    const logoName = logoMap[providerType];
    return `https://models.dev/logos/${logoName}.svg`;
};

// Provider logo component
const ProviderLogo = ({ providerType, className }: { providerType?: ProviderType; className?: string }) => {
    const logoUrl = getProviderLogoUrl(providerType);
    if (!logoUrl) return null;
    return <img src={logoUrl} alt="" className={cn('size-4 shrink-0 opacity-45 dark:invert dark:opacity-55', className)} />;
};

// Group models by provider
type GroupedModels = {
    providerName: string;
    providerType: ProviderType;
    models: ModelOption[];
};

export function ToolModelSelector({ value, onChange, placeholder, showProviderGuide = true, onNavigateToProviders }: ToolModelSelectorProps) {
    const { t } = useI18n();
    const { providers, isLoading: isProvidersLoading } = useProviders();
    const { toolModel: autoDetectedModel, isLoading: isToolModelLoading } = useToolModel();

    const [isOpen, setIsOpen] = useState(false);
    const [allProviderModels, setAllProviderModels] = useState<Record<string, ModelWithCapabilities[]>>({});
    const [isLoadingModels, setIsLoadingModels] = useState(false);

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
                    providerType: provider.type,
                    modelId: model.id,
                    value: `${provider.id}:${model.id}`,
                });
            }
        }
        return models;
    }, [providers, allProviderModels]);

    // Get selected model
    const selectedModel = useMemo(() => {
        if (!effectiveValue) return null;
        return allModels.find(m => m.value === effectiveValue) || null;
    }, [effectiveValue, allModels]);

    // Group models by provider, with selected provider/model first
    const groupedModels = useMemo(() => {
        const groups: GroupedModels[] = [];
        const seenProviders = new Set<string>();
        const selectedProviderName = selectedModel?.providerName;

        for (const model of allModels) {
            const providerKey = model.providerName;
            if (!seenProviders.has(providerKey)) {
                seenProviders.add(providerKey);
                groups.push({
                    providerName: providerKey,
                    providerType: model.providerType,
                    models: [],
                });
            }
            const group = groups.find(g => g.providerName === providerKey);
            if (group) {
                group.models.push(model);
            }
        }

        // Sort: selected provider first
        groups.sort((a, b) => {
            if (a.providerName === selectedProviderName) return -1;
            if (b.providerName === selectedProviderName) return 1;
            return 0;
        });

        // Sort models within each group: selected model first
        for (const group of groups) {
            group.models.sort((a, b) => {
                if (a.value === effectiveValue) return -1;
                if (b.value === effectiveValue) return 1;
                return 0;
            });
        }

        return groups;
    }, [allModels, selectedModel?.providerName, effectiveValue]);

    const displayText = useMemo(() => {
        if (selectedModel) return selectedModel.modelId;
        if (effectiveValue) return effectiveValue.split(':')[1] || effectiveValue;
        return null;
    }, [selectedModel, effectiveValue]);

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
            <Popover open={isOpen} onOpenChange={setIsOpen}>
                <PopoverTrigger asChild>
                    <Button variant="outline" role="combobox" aria-expanded={isOpen} className="w-full justify-between font-normal" disabled={isLoading}>
                        <span className="flex items-center gap-2 truncate">
                            {isLoading ? (
                                <>
                                    <Loader2 className="h-4 w-4 animate-spin" />
                                    <span className="text-muted-foreground">{t('common.loading')}</span>
                                </>
                            ) : displayText ? (
                                <>
                                    <ProviderLogo providerType={selectedModel?.providerType} />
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
                </PopoverTrigger>
                <PopoverContent className="w-[--radix-popover-trigger-width] p-0" align="start">
                    <Command>
                        <CommandInput placeholder={t('settings.toolModel.searchModels')} />
                        <CommandList>
                            <CommandEmpty>{t('settings.toolModel.noResults')}</CommandEmpty>
                            {groupedModels.map(group => (
                                <CommandGroup
                                    key={group.providerName}
                                    heading={
                                        <span className="inline-flex items-center gap-1.5">
                                            <ProviderLogo providerType={group.providerType} className="size-4" />
                                            <span>{group.providerName}</span>
                                        </span>
                                    }
                                >
                                    {group.models.map(model => {
                                        const isSelected = effectiveValue === model.value;
                                        const isAutoDetected = autoDetectedModel === model.value;
                                        return (
                                            <CommandItem
                                                key={model.value}
                                                value={model.value}
                                                keywords={[model.modelId, model.providerName]}
                                                onSelect={() => {
                                                    onChange(model.value);
                                                    setIsOpen(false);
                                                }}
                                                className="gap-2"
                                            >
                                                <Check className={cn('h-4 w-4 shrink-0', isSelected ? 'opacity-100' : 'opacity-0')} />
                                                <span className="truncate font-mono text-sm">{model.modelId}</span>
                                                {isAutoDetected && !value && (
                                                    <span className="ml-auto text-xs text-primary shrink-0">({t('settings.toolModel.recommended')})</span>
                                                )}
                                            </CommandItem>
                                        );
                                    })}
                                </CommandGroup>
                            ))}
                        </CommandList>
                    </Command>
                </PopoverContent>
            </Popover>
            {!value && autoDetectedModel && <p className="text-xs text-muted-foreground">{t('settings.toolModel.autoDetectedDesc')}</p>}
        </div>
    );
}
