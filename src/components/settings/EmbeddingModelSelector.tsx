import { useState, useMemo, useEffect } from 'react';
import { Button } from '@/components/ui/button';
import { Command, CommandEmpty, CommandGroup, CommandInput, CommandItem, CommandList } from '@/components/ui/command';
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover';
import { ProviderLogo, type ProviderType } from '@/components/ui/provider-logo';
import { useProviders, useI18n } from '@/hooks';
import { ChevronDown, Check, Loader2, HardDrive, Download } from 'lucide-react';
import { cn, extractModelId } from '@/lib/utils';
import { apiClient, ModelWithCapabilities, getLocalEmbeddingModels, downloadLocalEmbeddingModel, type LocalModelInfo } from '@/services';
import { isEmbeddingCapableProvider } from '@/lib/provider-constants';

interface EmbeddingModelSelectorProps {
    value?: string; // Format: "providerId:modelId" or just "modelId" for backward compatibility
    onChange: (value: string | undefined) => void;
    placeholder?: string;
}

interface EmbeddingModelOption {
    modelId: string;
    name: string;
    providerId: string;
    providerName: string;
    providerType: ProviderType;
    providerIcon?: string | null;
    value: string; // Format: "providerId:modelId"
}

// Well-known OpenAI embedding models (as fallback)
const OPENAI_EMBEDDING_MODELS = ['text-embedding-3-small', 'text-embedding-3-large', 'text-embedding-ada-002'];

// Well-known Google embedding models (as fallback)
const GOOGLE_EMBEDDING_MODELS = ['text-embedding-004', 'embedding-001'];

const DEFAULT_MODEL_ID = 'text-embedding-3-small';

// Check if a model is an embedding model based on capabilities or name pattern
function isEmbeddingModel(modelId: string, capabilities?: { embedding?: boolean }): boolean {
    // First check if the model has explicit embedding capability set
    if (capabilities?.embedding === true) {
        return true;
    }
    if (capabilities?.embedding === false) {
        return false;
    }

    // Fallback to name-based detection
    const lowerModelId = modelId.toLowerCase();
    return (
        lowerModelId.includes('embed') ||
        lowerModelId.includes('embedding') ||
        lowerModelId.includes('text-embedding') ||
        lowerModelId.includes('bge-') ||
        lowerModelId.includes('e5-') ||
        lowerModelId.includes('gte-') ||
        lowerModelId.includes('instructor') ||
        lowerModelId.includes('minilm') ||
        lowerModelId.includes('nomic-embed') ||
        lowerModelId.includes('mxbai-embed')
    );
}

// Group models by provider
type GroupedModels = {
    providerName: string;
    providerType: ProviderType;
    providerIcon?: string | null;
    models: EmbeddingModelOption[];
};

export function EmbeddingModelSelector({ value, onChange, placeholder }: EmbeddingModelSelectorProps) {
    const { t } = useI18n();
    const { providers, isLoading: isProvidersLoading } = useProviders();

    const [isOpen, setIsOpen] = useState(false);
    const [allProviderModels, setAllProviderModels] = useState<Record<string, ModelWithCapabilities[]>>({});
    const [isLoadingModels, setIsLoadingModels] = useState(false);
    const [localModels, setLocalModels] = useState<LocalModelInfo[]>([]);

    // Fetch local embedding models
    useEffect(() => {
        getLocalEmbeddingModels()
            .then(setLocalModels)
            .catch(() => setLocalModels([]));
    }, []);

    // Fetch all available models for each enabled provider that supports embeddings
    useEffect(() => {
        // Custom providers with a baseURL don't need an API key (e.g., Ollama, LM Studio)
        const embeddingProviders = providers.filter(p => p.enabled && isEmbeddingCapableProvider(p.type) && (p.apiKey || (p.type === 'custom' && p.baseURL)));
        if (embeddingProviders.length === 0) {
            setAllProviderModels({});
            return;
        }

        setIsLoadingModels(true);
        Promise.all(
            embeddingProviders.map(async provider => {
                try {
                    const resp = await apiClient.getProviderModels(provider.id);
                    return { providerId: provider.id, providerName: provider.name, providerType: provider.type, models: resp.models || [] };
                } catch {
                    // Fallback to stored availableModels if API fails
                    const availableModels = provider.availableModels || [];
                    return {
                        providerId: provider.id,
                        providerName: provider.name,
                        providerType: provider.type,
                        models: availableModels.map(m => ({
                            id: m.id,
                            name: m.name,
                            capabilities: m.capabilities || {},
                        })) as ModelWithCapabilities[],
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

    // Build local model options
    const localModelOptions = useMemo((): EmbeddingModelOption[] => {
        return localModels.map(m => ({
            modelId: m.id,
            name: m.name,
            providerId: '__local__',
            providerName: t('settings.memory.localModels'),
            providerType: 'custom' as ProviderType,
            value: `__local__:${m.id}`,
        }));
    }, [localModels, t]);

    // Build embedding model options from providers
    const allEmbeddingModels = useMemo(() => {
        const models: EmbeddingModelOption[] = [...localModelOptions];

        for (const provider of providers) {
            if (!provider.enabled) continue;
            if (!isEmbeddingCapableProvider(provider.type)) continue;
            // Custom providers with a baseURL don't need an API key (e.g., Ollama, LM Studio)
            if (!provider.apiKey && !(provider.type === 'custom' && provider.baseURL)) continue;

            const providerModels = allProviderModels[provider.id] || [];
            const embeddingModels = providerModels.filter(m => isEmbeddingModel(m.id, m.capabilities));

            // For OpenAI provider, use fallback models if no embedding models found
            if (provider.type === 'openai') {
                if (embeddingModels.length > 0) {
                    for (const model of embeddingModels) {
                        models.push({
                            modelId: model.id,
                            name: model.name || model.id,
                            providerId: provider.id,
                            providerName: provider.name,
                            providerType: provider.type,
                            providerIcon: provider.icon,
                            value: `${provider.id}:${model.id}`,
                        });
                    }
                } else {
                    for (const modelId of OPENAI_EMBEDDING_MODELS) {
                        models.push({
                            modelId,
                            name: modelId,
                            providerId: provider.id,
                            providerName: provider.name,
                            providerType: provider.type,
                            providerIcon: provider.icon,
                            value: `${provider.id}:${modelId}`,
                        });
                    }
                }
            } else if (provider.type === 'google') {
                if (embeddingModels.length > 0) {
                    for (const model of embeddingModels) {
                        models.push({
                            modelId: model.id,
                            name: model.name || model.id,
                            providerId: provider.id,
                            providerName: provider.name,
                            providerType: provider.type,
                            providerIcon: provider.icon,
                            value: `${provider.id}:${model.id}`,
                        });
                    }
                } else {
                    for (const modelId of GOOGLE_EMBEDDING_MODELS) {
                        models.push({
                            modelId,
                            name: modelId,
                            providerId: provider.id,
                            providerName: provider.name,
                            providerType: provider.type,
                            providerIcon: provider.icon,
                            value: `${provider.id}:${modelId}`,
                        });
                    }
                }
            } else if (provider.type === 'aihubmix' || provider.type === 'openrouter') {
                if (embeddingModels.length > 0) {
                    for (const model of embeddingModels) {
                        models.push({
                            modelId: model.id,
                            name: model.name || model.id,
                            providerId: provider.id,
                            providerName: provider.name,
                            providerType: provider.type,
                            providerIcon: provider.icon,
                            value: `${provider.id}:${model.id}`,
                        });
                    }
                } else {
                    for (const modelId of OPENAI_EMBEDDING_MODELS) {
                        models.push({
                            modelId,
                            name: modelId,
                            providerId: provider.id,
                            providerName: provider.name,
                            providerType: provider.type,
                            providerIcon: provider.icon,
                            value: `${provider.id}:${modelId}`,
                        });
                    }
                }
            } else {
                for (const model of embeddingModels) {
                    models.push({
                        modelId: model.id,
                        name: model.name || model.id,
                        providerId: provider.id,
                        providerName: provider.name,
                        providerType: provider.type,
                        value: `${provider.id}:${model.id}`,
                    });
                }
            }
        }

        return models;
    }, [providers, allProviderModels, localModelOptions]);

    // Find the first OpenAI or compatible provider for default model
    const defaultValue = useMemo(() => {
        const openaiProvider = providers.find(p => p.type === 'openai' && p.enabled && p.apiKey);
        if (openaiProvider) {
            return `${openaiProvider.id}:${DEFAULT_MODEL_ID}`;
        }
        const compatibleProvider = providers.find(p => (p.type === 'aihubmix' || p.type === 'openrouter') && p.enabled && p.apiKey);
        if (compatibleProvider) {
            return `${compatibleProvider.id}:${DEFAULT_MODEL_ID}`;
        }
        const firstProvider = providers.find(p => p.enabled && p.apiKey && isEmbeddingCapableProvider(p.type));
        if (firstProvider) {
            const defaultModelForProvider = firstProvider.type === 'google' ? GOOGLE_EMBEDDING_MODELS[0] : DEFAULT_MODEL_ID;
            return `${firstProvider.id}:${defaultModelForProvider}`;
        }
        return DEFAULT_MODEL_ID;
    }, [providers]);

    // Normalize value to handle backward compatibility (modelId only -> providerId:modelId)
    const normalizedValue = useMemo(() => {
        if (!value) return undefined;
        if (value.includes(':')) return value;
        const matchingModel = allEmbeddingModels.find(m => m.modelId === value);
        if (matchingModel) return matchingModel.value;
        const openaiProvider = providers.find(p => p.type === 'openai' && p.enabled && p.apiKey);
        if (openaiProvider) return `${openaiProvider.id}:${value}`;
        const compatibleProvider = providers.find(p => (p.type === 'aihubmix' || p.type === 'openrouter') && p.enabled && p.apiKey);
        if (compatibleProvider) return `${compatibleProvider.id}:${value}`;
        return value;
    }, [value, allEmbeddingModels, providers]);

    const effectiveValue = normalizedValue || defaultValue;

    // Get selected model
    const selectedModel = useMemo(() => {
        if (!effectiveValue) return null;
        return allEmbeddingModels.find(m => m.value === effectiveValue) || null;
    }, [effectiveValue, allEmbeddingModels]);

    // Group models by provider, with local models first, then selected provider
    const groupedModels = useMemo(() => {
        const groups: GroupedModels[] = [];
        const seenProviders = new Set<string>();
        const selectedProviderName = selectedModel?.providerName;

        for (const model of allEmbeddingModels) {
            const providerKey = model.providerName;
            if (!seenProviders.has(providerKey)) {
                seenProviders.add(providerKey);
                groups.push({
                    providerName: providerKey,
                    providerType: model.providerType,
                    providerIcon: model.providerIcon,
                    models: [],
                });
            }
            const group = groups.find(g => g.providerName === providerKey);
            if (group) {
                group.models.push(model);
            }
        }

        // Sort: local models first, then selected provider
        const localGroupName = t('settings.memory.localModels');
        groups.sort((a, b) => {
            if (a.providerName === localGroupName) return -1;
            if (b.providerName === localGroupName) return 1;
            if (a.providerName === selectedProviderName) return -1;
            if (b.providerName === selectedProviderName) return 1;
            return 0;
        });

        for (const group of groups) {
            group.models.sort((a, b) => {
                if (a.value === effectiveValue) return -1;
                if (b.value === effectiveValue) return 1;
                return 0;
            });
        }

        return groups;
    }, [allEmbeddingModels, selectedModel?.providerName, effectiveValue, t]);

    // Get display text for current value
    const displayText = useMemo(() => {
        if (selectedModel) return selectedModel.name;
        if (effectiveValue) return extractModelId(effectiveValue);
        return null;
    }, [selectedModel, effectiveValue]);

    const isLoading = isProvidersLoading || isLoadingModels;
    const isLocalSelected = effectiveValue?.startsWith('__local__:');

    // Handle selecting a local model — trigger download if needed
    const handleSelectLocalModel = (model: EmbeddingModelOption) => {
        const localInfo = localModels.find(m => m.id === model.modelId);
        if (localInfo && !localInfo.downloaded) {
            // Start download in background
            downloadLocalEmbeddingModel(localInfo.id).catch(console.error);
        }
        onChange(model.value);
        setIsOpen(false);
    };

    return (
        <div className="space-y-2">
            <Popover open={isOpen} onOpenChange={setIsOpen}>
                <PopoverTrigger asChild>
                    <Button
                        variant="outline"
                        size="lg"
                        role="combobox"
                        aria-expanded={isOpen}
                        className="w-full justify-between font-normal"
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
                                    {isLocalSelected ? (
                                        <HardDrive className="h-4 w-4 shrink-0 text-muted-foreground" />
                                    ) : (
                                        <ProviderLogo providerType={selectedModel?.providerType} icon={selectedModel?.providerIcon} />
                                    )}
                                    <span className="truncate font-mono text-sm">{displayText}</span>
                                    {!value && <span className="text-xs text-muted-foreground shrink-0">({t('settings.memory.defaultModel')})</span>}
                                </>
                            ) : (
                                <span className="text-muted-foreground">{placeholder || t('settings.memory.selectEmbeddingModel')}</span>
                            )}
                        </span>
                        {!isLoading && <ChevronDown className="ml-2 h-4 w-4 shrink-0 opacity-50" />}
                    </Button>
                </PopoverTrigger>
                <PopoverContent className="p-0" align="start" style={{ width: 'var(--radix-popover-trigger-width)' }}>
                    <Command>
                        <CommandInput placeholder={t('settings.memory.searchEmbeddingModels')} />
                        <CommandList>
                            <CommandEmpty>{t('settings.memory.noEmbeddingModelsFound')}</CommandEmpty>
                            {/* Clear selection option */}
                            {value && (
                                <CommandGroup>
                                    <CommandItem
                                        value="__clear__"
                                        onSelect={() => {
                                            onChange(undefined);
                                            setIsOpen(false);
                                        }}
                                        className="text-muted-foreground"
                                    >
                                        <Check className="h-4 w-4 shrink-0 opacity-0" />
                                        <span className="text-sm">{t('settings.memory.useDefaultEmbeddingModel')}</span>
                                    </CommandItem>
                                </CommandGroup>
                            )}
                            {groupedModels.map(group => {
                                const isLocalGroup = group.models[0]?.providerId === '__local__';
                                return (
                                    <CommandGroup
                                        key={group.providerName}
                                        heading={
                                            <span className="inline-flex items-center gap-1.5">
                                                {isLocalGroup ? (
                                                    <HardDrive className="size-4" />
                                                ) : (
                                                    <ProviderLogo providerType={group.providerType} icon={group.providerIcon} className="size-4" />
                                                )}
                                                <span>{group.providerName}</span>
                                            </span>
                                        }
                                    >
                                        {group.models.map(model => {
                                            const isSelected = effectiveValue === model.value;
                                            const isDefault = model.value === defaultValue;
                                            const localInfo = isLocalGroup ? localModels.find(m => m.id === model.modelId) : undefined;

                                            return (
                                                <CommandItem
                                                    key={model.value}
                                                    value={model.value}
                                                    keywords={[model.modelId, model.name, model.providerName].filter(Boolean)}
                                                    onSelect={() => {
                                                        if (isLocalGroup) {
                                                            handleSelectLocalModel(model);
                                                        } else {
                                                            onChange(model.value);
                                                            setIsOpen(false);
                                                        }
                                                    }}
                                                    className="gap-2"
                                                >
                                                    <Check className={cn('h-4 w-4 shrink-0', isSelected ? 'opacity-100' : 'opacity-0')} />
                                                    <span className="flex-1 text-left truncate font-mono text-sm">{model.name}</span>
                                                    {localInfo && (
                                                        <span className="flex items-center gap-1 text-xs text-muted-foreground shrink-0">
                                                            {localInfo.sizeLabel}
                                                            {!localInfo.downloaded && <Download className="h-3 w-3" />}
                                                        </span>
                                                    )}
                                                    {isDefault && (
                                                        <span className="text-xs text-muted-foreground shrink-0">({t('settings.memory.defaultModel')})</span>
                                                    )}
                                                </CommandItem>
                                            );
                                        })}
                                    </CommandGroup>
                                );
                            })}
                        </CommandList>
                    </Command>
                </PopoverContent>
            </Popover>
        </div>
    );
}
