import { useState, useMemo, useEffect, useRef } from 'react';
import { useVirtualizer } from '@tanstack/react-virtual';
import { Button } from '@/components/ui/button';
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover';
import { ProviderLogo, type ProviderType } from '@/components/ui/provider-logo';
import { useProviders, useI18n } from '@/hooks';
import { AlertCircle, Settings, ChevronDown, Check, Loader2, Search, X, Star } from 'lucide-react';
import { useFavoriteModels } from '@/hooks/useFavoriteModels';
import { pickFavoriteModels } from '@/lib/modelUtils';
import { cn, extractModelId } from '@/lib/utils';
import { apiClient, ModelWithCapabilities } from '@/services';
import { isProviderReady } from '@/lib/provider-constants';

interface VisionModelSelectorProps {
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
    providerIcon?: string | null;
    modelId: string;
    value: string; // providerId:modelId
}

type ListItem =
    | { type: 'clear' }
    | { type: 'header'; providerName: string; providerType?: ProviderType; providerIcon?: string | null; favorites?: boolean }
    | { type: 'model'; model: ModelOption; isSelected: boolean; section: 'favorites' | 'provider' };

export function VisionModelSelector({ value, onChange, placeholder, showProviderGuide = true, onNavigateToProviders }: VisionModelSelectorProps) {
    const { t } = useI18n();
    const { favorites } = useFavoriteModels();
    const { providers, isLoading: isProvidersLoading } = useProviders();

    const [isOpen, setIsOpen] = useState(false);
    const [search, setSearch] = useState('');
    const [allProviderModels, setAllProviderModels] = useState<Record<string, ModelWithCapabilities[]>>({});
    const [isLoadingModels, setIsLoadingModels] = useState(false);
    const [highlightedIndex, setHighlightedIndex] = useState(0);

    const parentRef = useRef<HTMLDivElement>(null);
    const inputRef = useRef<HTMLInputElement>(null);

    const hasConfiguredProviders = useMemo(() => {
        return providers.some(isProviderReady);
    }, [providers]);

    // Fetch all available models for each enabled provider
    useEffect(() => {
        const enabledProviders = providers.filter(isProviderReady);
        if (enabledProviders.length === 0) {
            setAllProviderModels({});
            return;
        }

        setIsLoadingModels(true);
        Promise.all(
            enabledProviders.map(async provider => {
                try {
                    const resp = await apiClient.getProviderModels(provider.id);
                    return { providerId: provider.id, models: resp.models || [] };
                } catch {
                    const availableModels = provider.availableModels || [];
                    return {
                        providerId: provider.id,
                        models: availableModels.map(m => ({ id: m.id, name: m.name, capabilities: m.capabilities || {} })) as ModelWithCapabilities[],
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

    // Build model options from enabled providers, keeping only vision-capable
    // models. Models with unknown capability (vision === undefined) are kept so a
    // missing capability database doesn't hide everything; only an explicit
    // vision === false excludes a model.
    const allModels = useMemo(() => {
        const models: ModelOption[] = [];
        for (const provider of providers) {
            if (!provider.enabled) continue;
            if (provider.type === 'acp') continue;
            if (!isProviderReady(provider)) continue;
            const providerModels = allProviderModels[provider.id] || [];
            for (const model of providerModels) {
                if (model.capabilities?.vision === false) continue;
                models.push({
                    providerId: provider.id,
                    providerName: provider.name,
                    providerType: provider.type,
                    providerIcon: provider.icon,
                    modelId: model.id,
                    value: `${provider.id}:${model.id}`,
                });
            }
        }
        return models;
    }, [providers, allProviderModels]);

    const selectedModel = useMemo(() => {
        if (!value) return null;
        return allModels.find(m => m.value === value) || null;
    }, [value, allModels]);

    const flatItems = useMemo(() => {
        const searchLower = search.toLowerCase().trim();
        const selectedProviderName = selectedModel?.providerName;

        const filteredModels = searchLower
            ? allModels.filter(m => m.modelId.toLowerCase().includes(searchLower) || m.providerName.toLowerCase().includes(searchLower))
            : allModels;

        const groups: Map<string, { providerType: ProviderType; providerIcon?: string | null; models: ModelOption[] }> = new Map();
        for (const model of filteredModels) {
            if (!groups.has(model.providerName)) {
                groups.set(model.providerName, { providerType: model.providerType, providerIcon: model.providerIcon, models: [] });
            }
            groups.get(model.providerName)!.models.push(model);
        }

        const sortedGroups = Array.from(groups.entries()).sort(([a], [b]) => {
            if (a === selectedProviderName) return -1;
            if (b === selectedProviderName) return 1;
            return 0;
        });

        for (const [, group] of sortedGroups) {
            group.models.sort((a, b) => {
                if (a.value === value) return -1;
                if (b.value === value) return 1;
                return 0;
            });
        }

        const items: ListItem[] = [];
        // "Disable" option at the top when a model is currently selected.
        if (value && !searchLower) {
            items.push({ type: 'clear' });
        }
        // Starred models (Settings → Providers, or the composer picker) come first.
        const starred = pickFavoriteModels(filteredModels, favorites);
        if (starred.length) {
            items.push({ type: 'header', providerName: t('chat.modelPicker.favorites'), favorites: true });
            for (const model of starred) {
                items.push({ type: 'model', model, isSelected: value === model.value, section: 'favorites' });
            }
        }
        for (const [providerName, group] of sortedGroups) {
            items.push({ type: 'header', providerName, providerType: group.providerType, providerIcon: group.providerIcon });
            for (const model of group.models) {
                items.push({ type: 'model', model, isSelected: value === model.value, section: 'provider' });
            }
        }
        return items;
    }, [allModels, search, selectedModel?.providerName, value, favorites, t]);

    const selectableIndices = useMemo(() => {
        return flatItems.map((item, index) => (item.type === 'model' || item.type === 'clear' ? index : -1)).filter(i => i !== -1);
    }, [flatItems]);

    const virtualizer = useVirtualizer({
        count: flatItems.length,
        getScrollElement: () => parentRef.current,
        estimateSize: index => (flatItems[index]?.type === 'header' ? 32 : 36),
        overscan: 10,
    });

    useEffect(() => {
        setHighlightedIndex(0);
    }, [search]);

    useEffect(() => {
        if (isOpen) {
            setSearch('');
            setHighlightedIndex(0);
            setTimeout(() => {
                inputRef.current?.focus();
                virtualizer.measure();
            }, 0);
        }
    }, [isOpen, virtualizer]);

    useEffect(() => {
        if (selectableIndices.length > 0 && highlightedIndex < selectableIndices.length) {
            virtualizer.scrollToIndex(selectableIndices[highlightedIndex], { align: 'auto' });
        }
    }, [highlightedIndex, selectableIndices, virtualizer]);

    const handleKeyDown = (e: React.KeyboardEvent) => {
        if (selectableIndices.length === 0) return;
        switch (e.key) {
            case 'ArrowDown':
                e.preventDefault();
                setHighlightedIndex(prev => Math.min(prev + 1, selectableIndices.length - 1));
                break;
            case 'ArrowUp':
                e.preventDefault();
                setHighlightedIndex(prev => Math.max(prev - 1, 0));
                break;
            case 'Enter':
                e.preventDefault();
                if (highlightedIndex < selectableIndices.length) {
                    const item = flatItems[selectableIndices[highlightedIndex]];
                    if (item.type === 'model') {
                        onChange(item.model.value);
                        setIsOpen(false);
                    } else if (item.type === 'clear') {
                        onChange(undefined);
                        setIsOpen(false);
                    }
                }
                break;
            case 'Escape':
                e.preventDefault();
                setIsOpen(false);
                break;
        }
    };

    const displayText = useMemo(() => {
        if (selectedModel) return selectedModel.modelId;
        if (value) return extractModelId(value);
        return null;
    }, [selectedModel, value]);

    const isLoading = isProvidersLoading || isLoadingModels;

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
                    <Button
                        variant="outline"
                        size="lg"
                        role="combobox"
                        aria-expanded={isOpen}
                        className="w-full justify-between font-normal"
                        disabled={isLoading}
                    >
                        <span className="flex min-w-0 items-center gap-2">
                            {isLoading ? (
                                <>
                                    <Loader2 className="h-4 w-4 animate-spin" />
                                    <span className="text-muted-foreground">{t('common.loading')}</span>
                                </>
                            ) : displayText ? (
                                <>
                                    <ProviderLogo providerType={selectedModel?.providerType} icon={selectedModel?.providerIcon} />
                                    <span className="truncate font-mono text-sm">{displayText}</span>
                                </>
                            ) : (
                                <span className="text-muted-foreground">{placeholder || t('settings.visionModel.selectModel')}</span>
                            )}
                        </span>
                        {!isLoading && <ChevronDown className="ml-2 h-4 w-4 shrink-0 opacity-50" />}
                    </Button>
                </PopoverTrigger>
                <PopoverContent className="p-0" align="start" style={{ width: 'var(--radix-popover-trigger-width)' }} onKeyDown={handleKeyDown}>
                    <div className="flex items-center border-b px-3">
                        <Search className="h-4 w-4 shrink-0 opacity-50" />
                        <input
                            ref={inputRef}
                            type="text"
                            placeholder={t('settings.toolModel.searchModels')}
                            value={search}
                            onChange={e => setSearch(e.target.value)}
                            className="flex h-10 w-full rounded-md bg-transparent py-3 px-2 text-sm outline-none placeholder:text-muted-foreground disabled:cursor-not-allowed disabled:opacity-50"
                        />
                    </div>
                    <div ref={parentRef} className="max-h-[300px] overflow-y-auto p-1">
                        {flatItems.length === 0 ? (
                            <div className="py-6 text-center text-sm text-muted-foreground">{t('settings.toolModel.noResults')}</div>
                        ) : (
                            <div style={{ height: `${virtualizer.getTotalSize()}px`, width: '100%', position: 'relative' }}>
                                {virtualizer.getVirtualItems().map(virtualRow => {
                                    const item = flatItems[virtualRow.index];
                                    const isHighlighted = selectableIndices[highlightedIndex] === virtualRow.index;

                                    if (item.type === 'clear') {
                                        return (
                                            <div
                                                key="clear"
                                                style={{
                                                    position: 'absolute',
                                                    top: 0,
                                                    left: 0,
                                                    width: '100%',
                                                    height: `${virtualRow.size}px`,
                                                    transform: `translateY(${virtualRow.start}px)`,
                                                }}
                                                className="py-px cursor-pointer select-none border-b border-border/40"
                                                onClick={() => {
                                                    onChange(undefined);
                                                    setIsOpen(false);
                                                }}
                                                onMouseEnter={() => {
                                                    const idx = selectableIndices.indexOf(virtualRow.index);
                                                    if (idx !== -1) setHighlightedIndex(idx);
                                                }}
                                            >
                                                <div className={cn('flex h-full items-center gap-2 px-2 text-sm rounded-sm', isHighlighted && 'bg-muted/50')}>
                                                    <X className="h-4 w-4 shrink-0 text-muted-foreground" />
                                                    <span className="text-muted-foreground">{t('settings.visionModel.disable')}</span>
                                                </div>
                                            </div>
                                        );
                                    }

                                    if (item.type === 'header') {
                                        return (
                                            <div
                                                key={item.favorites ? 'header-favorites' : `header-${item.providerName}`}
                                                style={{
                                                    position: 'absolute',
                                                    top: 0,
                                                    left: 0,
                                                    width: '100%',
                                                    height: `${virtualRow.size}px`,
                                                    transform: `translateY(${virtualRow.start}px)`,
                                                }}
                                                className="px-2 py-1.5 text-xs font-medium text-muted-foreground"
                                            >
                                                <span className="inline-flex items-center gap-1.5">
                                                    {item.favorites ? (
                                                        <Star className="size-4 p-0.5" />
                                                    ) : (
                                                        <ProviderLogo providerType={item.providerType} icon={item.providerIcon} className="size-4" />
                                                    )}
                                                    <span>{item.providerName}</span>
                                                </span>
                                            </div>
                                        );
                                    }

                                    return (
                                        <div
                                            key={`${item.section}:${item.model.value}`}
                                            style={{
                                                position: 'absolute',
                                                top: 0,
                                                left: 0,
                                                width: '100%',
                                                height: `${virtualRow.size}px`,
                                                transform: `translateY(${virtualRow.start}px)`,
                                            }}
                                            className="py-px cursor-pointer select-none"
                                            onClick={() => {
                                                onChange(item.model.value);
                                                setIsOpen(false);
                                            }}
                                            onMouseEnter={() => {
                                                const idx = selectableIndices.indexOf(virtualRow.index);
                                                if (idx !== -1) setHighlightedIndex(idx);
                                            }}
                                        >
                                            <div
                                                className={cn(
                                                    'flex h-full items-center gap-2 px-2 text-sm rounded-sm',
                                                    isHighlighted && 'bg-muted/50',
                                                    item.isSelected && !isHighlighted && 'bg-muted/60'
                                                )}
                                            >
                                                <Check className={cn('h-4 w-4 shrink-0', item.isSelected ? 'opacity-100' : 'opacity-0')} />
                                                <span className="truncate font-mono text-sm">{item.model.modelId}</span>
                                            </div>
                                        </div>
                                    );
                                })}
                            </div>
                        )}
                    </div>
                </PopoverContent>
            </Popover>
        </div>
    );
}
