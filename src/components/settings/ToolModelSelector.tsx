import { useState, useMemo, useEffect, useRef, useCallback } from 'react';
import { useVirtualizer } from '@tanstack/react-virtual';
import { Button } from '@/components/ui/button';
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover';
import { ProviderLogo, type ProviderType } from '@/components/ui/provider-logo';
import { useProviders, useI18n, useToolModel } from '@/hooks';
import { AlertCircle, Settings, ChevronDown, Check, Loader2, Search, FlaskConical, CheckCircle2, XCircle, AlertTriangle, X, Star } from 'lucide-react';
import { useFavoriteModels } from '@/hooks/useFavoriteModels';
import { pickFavoriteModels } from '@/lib/modelUtils';
import { cn, extractModelId } from '@/lib/utils';
import { apiClient, ModelWithCapabilities, ToolModelTestResult } from '@/services';
import { isProviderReady } from '@/lib/provider-constants';

// Frontend guard matching the backend's 90s test timeout (kept slightly
// higher so the backend's own timeout error arrives first when it can).
const TEST_REQUEST_TIMEOUT_MS = 100_000;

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
    providerIcon?: string | null;
    modelId: string;
    value: string; // providerId:modelId
}

// Flat list item type for virtualization
type ListItem =
    | { type: 'use-default' }
    | { type: 'header'; providerName: string; providerType?: ProviderType; providerIcon?: string | null; favorites?: boolean }
    | { type: 'model'; model: ModelOption; isSelected: boolean; isAutoDetected: boolean; section: 'favorites' | 'provider' };

export function ToolModelSelector({ value, onChange, placeholder, showProviderGuide = true, onNavigateToProviders }: ToolModelSelectorProps) {
    const { t } = useI18n();
    const { providers, isLoading: isProvidersLoading } = useProviders();
    const { toolModel: autoDetectedModel, isLoading: isToolModelLoading } = useToolModel();
    const { favorites } = useFavoriteModels();

    const [isOpen, setIsOpen] = useState(false);
    const [search, setSearch] = useState('');
    const [allProviderModels, setAllProviderModels] = useState<Record<string, ModelWithCapabilities[]>>({});
    const [isLoadingModels, setIsLoadingModels] = useState(false);
    const [highlightedIndex, setHighlightedIndex] = useState(0);
    const [isTesting, setIsTesting] = useState(false);
    const [testResult, setTestResult] = useState<ToolModelTestResult | null>(null);

    const parentRef = useRef<HTMLDivElement>(null);
    const inputRef = useRef<HTMLInputElement>(null);
    const isInitialMount = useRef(true);
    const previousEffectiveValue = useRef<string | null | undefined>(undefined);
    // Monotonic id of the latest test run; stale runs must not touch state.
    const testSeqRef = useRef(0);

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
                    return { providerId: provider.id, providerName: provider.name, models: resp.models || [] };
                } catch {
                    // Fallback to stored availableModels if API fails
                    // provider.models is now string[] of enabled IDs, get full data from availableModels
                    const availableModels = provider.availableModels || [];
                    return {
                        providerId: provider.id,
                        providerName: provider.name,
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

    // Get effective value (user selection or auto-detected)
    const effectiveValue = value || autoDetectedModel;

    // Build all model options from enabled providers' all available models
    // Filter out ACP providers as they are not suitable for tool model usage
    const allModels = useMemo(() => {
        const models: ModelOption[] = [];
        for (const provider of providers) {
            if (!provider.enabled) continue;
            // Skip ACP providers - they manage their own tools and are not suitable as tool models
            if (provider.type === 'acp') continue;
            if (!isProviderReady(provider)) continue;
            const providerModels = allProviderModels[provider.id] || [];
            for (const model of providerModels) {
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

    // Get selected model
    const selectedModel = useMemo(() => {
        if (!effectiveValue) return null;
        return allModels.find(m => m.value === effectiveValue) || null;
    }, [effectiveValue, allModels]);

    // Filter and group models, then flatten for virtualization
    const flatItems = useMemo(() => {
        const searchLower = search.toLowerCase().trim();
        const selectedProviderId = selectedModel?.providerId;

        // Filter models by search
        const filteredModels = searchLower
            ? allModels.filter(m => m.modelId.toLowerCase().includes(searchLower) || m.providerName.toLowerCase().includes(searchLower))
            : allModels;

        // Group by provider id — two custom providers can share a display name
        // (both "openai", say) and must still get their own headers.
        const groups: Map<string, { providerName: string; providerType: ProviderType; providerIcon?: string | null; models: ModelOption[] }> = new Map();
        for (const model of filteredModels) {
            if (!groups.has(model.providerId)) {
                groups.set(model.providerId, {
                    providerName: model.providerName,
                    providerType: model.providerType,
                    providerIcon: model.providerIcon,
                    models: [],
                });
            }
            groups.get(model.providerId)!.models.push(model);
        }

        // Sort groups: selected provider first
        const sortedGroups = Array.from(groups.entries()).sort(([a], [b]) => {
            if (a === selectedProviderId) return -1;
            if (b === selectedProviderId) return 1;
            return 0;
        });

        // Sort models within each group: selected model first
        for (const [, group] of sortedGroups) {
            group.models.sort((a, b) => {
                if (a.value === effectiveValue) return -1;
                if (b.value === effectiveValue) return 1;
                return 0;
            });
        }

        // Flatten to list items
        const items: ListItem[] = [];

        // Add "use default" option at the top when user has explicitly selected a model
        if (value && !searchLower) {
            items.push({ type: 'use-default' });
        }

        // Starred models (Settings → Providers, or the composer picker) come first.
        const starred = pickFavoriteModels(filteredModels, favorites);
        if (starred.length) {
            items.push({ type: 'header', providerName: t('chat.modelPicker.favorites'), favorites: true });
            for (const model of starred) {
                items.push({
                    type: 'model',
                    model,
                    isSelected: effectiveValue === model.value,
                    isAutoDetected: autoDetectedModel === model.value && !value,
                    section: 'favorites',
                });
            }
        }

        for (const [, group] of sortedGroups) {
            items.push({ type: 'header', providerName: group.providerName, providerType: group.providerType, providerIcon: group.providerIcon });
            for (const model of group.models) {
                items.push({
                    type: 'model',
                    model,
                    isSelected: effectiveValue === model.value,
                    isAutoDetected: autoDetectedModel === model.value && !value,
                    section: 'provider',
                });
            }
        }

        return items;
    }, [allModels, search, selectedModel?.providerId, effectiveValue, autoDetectedModel, value, favorites, t]);

    // Get selectable items for keyboard navigation (models and use-default)
    const selectableIndices = useMemo(() => {
        return flatItems.map((item, index) => (item.type === 'model' || item.type === 'use-default' ? index : -1)).filter(i => i !== -1);
    }, [flatItems]);

    const virtualizer = useVirtualizer({
        count: flatItems.length,
        getScrollElement: () => parentRef.current,
        estimateSize: index => (flatItems[index]?.type === 'header' ? 32 : 36),
        overscan: 10,
    });

    // Reset highlight when search changes
    useEffect(() => {
        setHighlightedIndex(0);
    }, [search]);

    // Reset search and highlight when popup opens, and re-measure virtualizer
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

    // Scroll highlighted item into view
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
                    } else if (item.type === 'use-default') {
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
        if (effectiveValue) return extractModelId(effectiveValue);
        return null;
    }, [selectedModel, effectiveValue]);

    const isLoading = isProvidersLoading || isToolModelLoading || isLoadingModels;

    const handleTest = useCallback(async () => {
        if (!effectiveValue) return;

        // Supersede any in-flight test instead of refusing to start: with an
        // isTesting guard here, one hung request left the spinner stuck forever
        // and silently blocked tests for every model selected afterwards.
        const seq = ++testSeqRef.current;
        setIsTesting(true);
        setTestResult(null);

        try {
            const result = await apiClient.testToolModel(effectiveValue, AbortSignal.timeout(TEST_REQUEST_TIMEOUT_MS));
            if (seq !== testSeqRef.current) return;
            setTestResult(result);
        } catch (error) {
            if (seq !== testSeqRef.current) return;
            setTestResult({
                success: false,
                error: error instanceof Error ? (error.name === 'TimeoutError' ? t('settings.toolModel.testTimedOut') : error.message) : 'Test failed',
                metrics: { totalTimeMs: 0 },
            });
        } finally {
            if (seq === testSeqRef.current) setIsTesting(false);
        }
    }, [effectiveValue, t]);

    // Auto-run test when model changes (not on initial mount)
    useEffect(() => {
        // Skip initial mount
        if (isInitialMount.current) {
            isInitialMount.current = false;
            previousEffectiveValue.current = effectiveValue;
            return;
        }

        // Only run test if value actually changed
        if (previousEffectiveValue.current !== effectiveValue) {
            previousEffectiveValue.current = effectiveValue;
            setTestResult(null);

            // Auto-run test if we have a valid model
            if (effectiveValue) {
                handleTest();
            }
        }
    }, [effectiveValue, handleTest]);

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
            <div className="flex gap-2 items-stretch">
                <Popover open={isOpen} onOpenChange={setIsOpen}>
                    <PopoverTrigger asChild>
                        <Button
                            variant="outline"
                            size="lg"
                            role="combobox"
                            aria-expanded={isOpen}
                            className="flex-1 justify-between font-normal"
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
                                <div
                                    style={{
                                        height: `${virtualizer.getTotalSize()}px`,
                                        width: '100%',
                                        position: 'relative',
                                    }}
                                >
                                    {virtualizer.getVirtualItems().map(virtualRow => {
                                        const item = flatItems[virtualRow.index];
                                        const isHighlighted = selectableIndices[highlightedIndex] === virtualRow.index;

                                        if (item.type === 'use-default') {
                                            return (
                                                <div
                                                    key="use-default"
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
                                                    <div
                                                        className={cn('flex h-full items-center gap-2 px-2 text-sm rounded-sm', isHighlighted && 'bg-muted/50')}
                                                    >
                                                        <X className="h-4 w-4 shrink-0 text-muted-foreground" />
                                                        <span className="text-muted-foreground">{t('settings.toolModel.useDefault')}</span>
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
                                                    {item.isAutoDetected && (
                                                        <span className="ml-auto text-xs text-muted-foreground shrink-0">
                                                            ({t('settings.toolModel.recommended')})
                                                        </span>
                                                    )}
                                                </div>
                                            </div>
                                        );
                                    })}
                                </div>
                            )}
                        </div>
                    </PopoverContent>
                </Popover>
                <Button
                    variant="outline"
                    onClick={handleTest}
                    disabled={isLoading || isTesting || !effectiveValue}
                    className="shrink-0 h-auto px-3"
                    title={t('settings.toolModel.test')}
                >
                    {isTesting ? <Loader2 className="h-4 w-4 animate-spin" /> : <FlaskConical className="h-4 w-4" />}
                </Button>
            </div>

            {/* Test result display */}
            {testResult &&
                (() => {
                    const totalTime = testResult.metrics.totalTimeMs;
                    const inputPrice = testResult.pricing?.input;
                    const outputPrice = testResult.pricing?.output;
                    const isUnusable = testResult.success && totalTime > 5000;
                    const isSlow = testResult.success && totalTime > 2500 && totalTime <= 5000;
                    // Price threshold for expensive models - tool model is called frequently
                    // Input > $0.80/M tokens or Output > $4.00/M tokens is considered expensive
                    const isExpensive =
                        testResult.success && ((inputPrice !== undefined && inputPrice > 0.8) || (outputPrice !== undefined && outputPrice > 4));

                    // Determine status: failed, unusable (>5s), expensive (high price), slow (>2.5s), or good
                    const status = !testResult.success ? 'failed' : isUnusable ? 'unusable' : isExpensive ? 'expensive' : isSlow ? 'slow' : 'good';

                    const statusConfig = {
                        failed: {
                            border: 'border-border bg-muted/30',
                            icon: <XCircle className="h-4 w-4 text-destructive/70 mt-0.5 shrink-0" />,
                            title: t('settings.toolModel.testFailed'),
                            titleClass: 'text-destructive/90 dark:text-destructive/80',
                        },
                        unusable: {
                            border: 'border-border bg-muted/30',
                            icon: <XCircle className="h-4 w-4 text-destructive/70 mt-0.5 shrink-0" />,
                            title: t('settings.toolModel.testUnusable'),
                            titleClass: 'text-destructive/90 dark:text-destructive/80',
                        },
                        expensive: {
                            border: 'border-border bg-muted/30',
                            icon: <AlertTriangle className="h-4 w-4 text-amber-600/70 dark:text-amber-500/70 mt-0.5 shrink-0" />,
                            title: t('settings.toolModel.testExpensive'),
                            titleClass: 'text-amber-700/90 dark:text-amber-500/80',
                        },
                        slow: {
                            border: 'border-border bg-muted/30',
                            icon: <AlertTriangle className="h-4 w-4 text-amber-600/70 dark:text-amber-500/70 mt-0.5 shrink-0" />,
                            title: t('settings.toolModel.testSlow'),
                            titleClass: 'text-amber-700/90 dark:text-amber-500/80',
                        },
                        good: {
                            border: 'border-border bg-muted/30',
                            icon: <CheckCircle2 className="h-4 w-4 text-emerald-600/70 dark:text-emerald-500/70 mt-0.5 shrink-0" />,
                            title: t('settings.toolModel.testSuccess'),
                            titleClass: 'text-emerald-700/90 dark:text-emerald-500/80',
                        },
                    };

                    const config = statusConfig[status];

                    // Format price for display
                    const formatPrice = (price: number | undefined) => {
                        if (price === undefined) return '-';
                        return `$${price.toFixed(2)}`;
                    };

                    return (
                        <div className={cn('p-3 rounded-lg border text-sm', config.border)}>
                            <div className="flex items-start gap-2">
                                {config.icon}
                                <div className="flex-1 min-w-0">
                                    <p className={cn('font-medium', config.titleClass)}>{config.title}</p>
                                    {testResult.success ? (
                                        <>
                                            <p className="text-xs text-muted-foreground mt-1">
                                                {t('settings.toolModel.selectedTools')}:{' '}
                                                <span className="font-mono">{testResult.selectedTools?.join(', ')}</span>
                                            </p>
                                            <div className="flex flex-wrap gap-x-4 gap-y-1 mt-2 text-xs text-muted-foreground">
                                                <span>
                                                    {t('settings.toolModel.totalTime')}: <span className="font-mono">{totalTime}ms</span>
                                                </span>
                                                {inputPrice !== undefined && (
                                                    <span>
                                                        Input: <span className="font-mono">{formatPrice(inputPrice)}/M</span>
                                                    </span>
                                                )}
                                                {outputPrice !== undefined && (
                                                    <span>
                                                        Output: <span className="font-mono">{formatPrice(outputPrice)}/M</span>
                                                    </span>
                                                )}
                                            </div>
                                        </>
                                    ) : (
                                        <p className="text-xs text-muted-foreground mt-1">{testResult.error}</p>
                                    )}
                                </div>
                            </div>
                        </div>
                    );
                })()}

            {!value && autoDetectedModel && <p className="text-xs text-muted-foreground">{t('settings.toolModel.autoDetectedDesc')}</p>}
        </div>
    );
}
