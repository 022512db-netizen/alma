import { useState, useMemo, useRef, useEffect } from 'react';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import { useProviders, useI18n } from '@/hooks';
import { ChevronDown, Check, Search, Loader2 } from 'lucide-react';
import { cn } from '@/lib/utils';
import { apiClient, ModelWithCapabilities } from '@/services';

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
    value: string; // Format: "providerId:modelId"
}

// Well-known OpenAI embedding models (as fallback)
const OPENAI_EMBEDDING_MODELS = ['text-embedding-3-small', 'text-embedding-3-large', 'text-embedding-ada-002'];

// Well-known Google embedding models (as fallback)
const GOOGLE_EMBEDDING_MODELS = ['text-embedding-004', 'embedding-001'];

const DEFAULT_MODEL_ID = 'text-embedding-3-small';

// Check if a model is likely an embedding model based on its name
function isEmbeddingModel(modelId: string): boolean {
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

export function EmbeddingModelSelector({ value, onChange, placeholder }: EmbeddingModelSelectorProps) {
    const { t } = useI18n();
    const { providers, isLoading: isProvidersLoading } = useProviders();

    const [isOpen, setIsOpen] = useState(false);
    const [search, setSearch] = useState('');
    const [allProviderModels, setAllProviderModels] = useState<Record<string, ModelWithCapabilities[]>>({});
    const [isLoadingModels, setIsLoadingModels] = useState(false);
    const containerRef = useRef<HTMLDivElement>(null);

    // Fetch all available models for each enabled provider that supports embeddings (OpenAI, Google, and custom)
    useEffect(() => {
        const embeddingProviders = providers.filter(p => p.enabled && p.apiKey && (p.type === 'openai' || p.type === 'google' || p.type === 'custom'));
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
                    // Fallback to stored models if API fails
                    return {
                        providerId: provider.id,
                        providerName: provider.name,
                        providerType: provider.type,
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

    // Build embedding model options from providers
    const allEmbeddingModels = useMemo(() => {
        const models: EmbeddingModelOption[] = [];

        for (const provider of providers) {
            if (!provider.enabled || !provider.apiKey) continue;
            if (provider.type !== 'openai' && provider.type !== 'google' && provider.type !== 'custom') continue;

            const providerModels = allProviderModels[provider.id] || [];

            // For OpenAI providers, filter to embedding models or use fallback list
            if (provider.type === 'openai') {
                const embeddingModels = providerModels.filter(m => isEmbeddingModel(m.id));

                if (embeddingModels.length > 0) {
                    for (const model of embeddingModels) {
                        models.push({
                            modelId: model.id,
                            name: model.name || model.id,
                            providerId: provider.id,
                            providerName: provider.name,
                            value: `${provider.id}:${model.id}`,
                        });
                    }
                } else {
                    // Fallback to well-known OpenAI embedding models
                    for (const modelId of OPENAI_EMBEDDING_MODELS) {
                        models.push({
                            modelId: modelId,
                            name: modelId,
                            providerId: provider.id,
                            providerName: provider.name,
                            value: `${provider.id}:${modelId}`,
                        });
                    }
                }
            } else if (provider.type === 'google') {
                // For Google providers, filter to embedding models or use fallback list
                const embeddingModels = providerModels.filter(m => isEmbeddingModel(m.id));

                if (embeddingModels.length > 0) {
                    for (const model of embeddingModels) {
                        models.push({
                            modelId: model.id,
                            name: model.name || model.id,
                            providerId: provider.id,
                            providerName: provider.name,
                            value: `${provider.id}:${model.id}`,
                        });
                    }
                } else {
                    // Fallback to well-known Google embedding models
                    for (const modelId of GOOGLE_EMBEDDING_MODELS) {
                        models.push({
                            modelId: modelId,
                            name: modelId,
                            providerId: provider.id,
                            providerName: provider.name,
                            value: `${provider.id}:${modelId}`,
                        });
                    }
                }
            } else if (provider.type === 'custom') {
                // For custom providers, show all models that look like embedding models
                const embeddingModels = providerModels.filter(m => isEmbeddingModel(m.id));
                for (const model of embeddingModels) {
                    models.push({
                        modelId: model.id,
                        name: model.name || model.id,
                        providerId: provider.id,
                        providerName: provider.name,
                        value: `${provider.id}:${model.id}`,
                    });
                }
            }
        }

        return models;
    }, [providers, allProviderModels]);

    // Find the first OpenAI provider for default model
    const defaultValue = useMemo(() => {
        const openaiProvider = providers.find(p => p.type === 'openai' && p.enabled && p.apiKey);
        if (openaiProvider) {
            return `${openaiProvider.id}:${DEFAULT_MODEL_ID}`;
        }
        // Fallback to first available provider
        const firstProvider = providers.find(p => p.enabled && p.apiKey && (p.type === 'openai' || p.type === 'google' || p.type === 'custom'));
        if (firstProvider) {
            const defaultModelForProvider = firstProvider.type === 'google' ? GOOGLE_EMBEDDING_MODELS[0] : DEFAULT_MODEL_ID;
            return `${firstProvider.id}:${defaultModelForProvider}`;
        }
        return DEFAULT_MODEL_ID;
    }, [providers]);

    // Normalize value to handle backward compatibility (modelId only -> providerId:modelId)
    const normalizedValue = useMemo(() => {
        if (!value) return undefined;
        // If value already contains ":", it's in the new format
        if (value.includes(':')) return value;
        // Otherwise, try to find a matching model and use its full value
        const matchingModel = allEmbeddingModels.find(m => m.modelId === value);
        if (matchingModel) return matchingModel.value;
        // Fallback: prepend with first OpenAI provider
        const openaiProvider = providers.find(p => p.type === 'openai' && p.enabled && p.apiKey);
        if (openaiProvider) return `${openaiProvider.id}:${value}`;
        return value;
    }, [value, allEmbeddingModels, providers]);

    const effectiveValue = normalizedValue || defaultValue;

    // Filter models by search
    const filteredModels = useMemo(() => {
        if (!search.trim()) return allEmbeddingModels;
        const searchLower = search.toLowerCase();
        return allEmbeddingModels.filter(m => m.modelId.toLowerCase().includes(searchLower) || m.providerName.toLowerCase().includes(searchLower));
    }, [allEmbeddingModels, search]);

    // Group models by provider
    const groupedModels = useMemo(() => {
        const groups: Record<string, EmbeddingModelOption[]> = {};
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
        const model = allEmbeddingModels.find(m => m.value === effectiveValue);
        if (model) return model.name;
        // Fallback: show just the model ID part
        const parts = effectiveValue.split(':');
        return parts.length > 1 ? parts[1] : effectiveValue;
    }, [effectiveValue, allEmbeddingModels]);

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

    const isLoading = isProvidersLoading || isLoadingModels;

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
                                {!value && <span className="text-xs text-muted-foreground shrink-0">({t('settings.memory.defaultModel')})</span>}
                            </>
                        ) : (
                            <span className="text-muted-foreground">{placeholder || t('settings.memory.selectEmbeddingModel')}</span>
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
                                    placeholder={t('settings.memory.searchEmbeddingModels')}
                                    value={search}
                                    onChange={e => setSearch(e.target.value)}
                                    className="pl-7 h-6 py-0.5 text-sm"
                                    autoFocus
                                />
                            </div>
                        </div>
                        <div className="max-h-[300px] overflow-y-auto">
                            <div className="p-1">
                                {/* Clear selection option */}
                                {value && (
                                    <button
                                        className={cn(
                                            'relative flex w-full cursor-pointer select-none items-center rounded-sm py-1.5 pr-8 pl-2 text-sm outline-none transition-colors',
                                            'hover:bg-primary/15 dark:hover:bg-primary/25 text-muted-foreground'
                                        )}
                                        onClick={() => {
                                            onChange(undefined);
                                            setIsOpen(false);
                                            setSearch('');
                                        }}
                                    >
                                        <span className="text-sm">{t('settings.memory.useDefaultEmbeddingModel')}</span>
                                    </button>
                                )}

                                {Object.keys(groupedModels).length === 0 ? (
                                    <div className="py-6 text-center text-sm text-muted-foreground">{t('settings.memory.noEmbeddingModelsFound')}</div>
                                ) : (
                                    Object.entries(groupedModels).map(([providerName, models]) => (
                                        <div key={providerName}>
                                            <div className="px-2 py-1.5 text-xs font-semibold text-muted-foreground">{providerName}</div>
                                            {models.map(model => {
                                                const isSelected = effectiveValue === model.value;
                                                const isDefault = model.value === defaultValue;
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
                                                        <div className="flex flex-col items-start">
                                                            <span className="font-mono text-sm">{model.name}</span>
                                                            {isDefault && (
                                                                <span className="text-xs text-muted-foreground">{t('settings.memory.defaultModel')}</span>
                                                            )}
                                                        </div>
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
        </div>
    );
}
