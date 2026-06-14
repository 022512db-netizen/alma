import { useEffect, useMemo, useState } from 'react';
import { Loader2 } from 'lucide-react';
import { SafePromptInputModelCombobox, type ModelOption } from '@/components/ai-elements/prompt-input';
import { Button } from '@/components/ui/button';
import { type ProviderType } from '@/components/ui/provider-logo';
import { useI18n, useProviders } from '@/hooks';
import { extractModelId } from '@/lib/utils';
import { apiClient, type ModelWithCapabilities } from '@/services';

interface AgentModelSelectorProps {
    value?: string;
    onChange: (value: string | undefined) => void;
    placeholder?: string;
}

const INHERITED_MODEL_VALUE = '__agent_inherit_parent_model__';
const SETTINGS_COMBOBOX_CLASSNAME = 'w-full justify-between h-10 rounded-md border border-input bg-transparent !px-3 text-sm hover:!bg-transparent';

export function AgentModelSelector({ value, onChange, placeholder }: AgentModelSelectorProps) {
    const { t } = useI18n();
    const { providers, isLoading: isProvidersLoading } = useProviders();

    const [allProviderModels, setAllProviderModels] = useState<Record<string, ModelWithCapabilities[]>>({});
    const [isLoadingModels, setIsLoadingModels] = useState(false);

    useEffect(() => {
        const enabledProviders = providers.filter(provider => {
            if (!provider.enabled) return false;
            if (provider.type === 'plugin') return provider.isAuthenticated;
            return !!provider.apiKey || (provider.type === 'custom' && !!provider.baseURL);
        });

        if (enabledProviders.length === 0) {
            setAllProviderModels({});
            return;
        }

        let cancelled = false;
        setIsLoadingModels(true);

        Promise.all(
            enabledProviders.map(async provider => {
                try {
                    const response = await apiClient.getProviderModels(provider.id);
                    return { providerId: provider.id, models: response.models || [] };
                } catch {
                    const fallbackModels = provider.availableModels || [];
                    return {
                        providerId: provider.id,
                        models: fallbackModels.map(model => ({
                            id: model.id,
                            name: model.name,
                            capabilities: model.capabilities || {},
                        })) as ModelWithCapabilities[],
                    };
                }
            })
        )
            .then(results => {
                if (cancelled) return;

                const nextMap: Record<string, ModelWithCapabilities[]> = {};
                for (const result of results) {
                    nextMap[result.providerId] = result.models;
                }
                setAllProviderModels(nextMap);
            })
            .finally(() => {
                if (!cancelled) {
                    setIsLoadingModels(false);
                }
            });

        return () => {
            cancelled = true;
        };
    }, [providers]);

    const normalizedValue = value?.trim() ? value : undefined;
    const inheritLabel = placeholder || t('settings.agents.preferredModelPlaceholder', 'Inherit parent conversation model');
    const defaultsGroupLabel = t('settings.agents.modelDefaultsGroup', 'Defaults');

    const modelOptions = useMemo<ModelOption[]>(() => {
        const options: ModelOption[] = [
            {
                value: INHERITED_MODEL_VALUE,
                label: inheritLabel,
                providerName: defaultsGroupLabel,
            },
        ];

        for (const provider of providers) {
            if (!provider.enabled) continue;
            if (provider.type === 'plugin') {
                if (!provider.isAuthenticated) continue;
            } else if (!provider.apiKey && !(provider.type === 'custom' && provider.baseURL)) {
                continue;
            }

            const providerModels = allProviderModels[provider.id] || [];
            for (const model of providerModels) {
                options.push({
                    value: `${provider.id}:${model.id}`,
                    label: model.name || model.id,
                    modelId: model.id,
                    providerName: provider.name,
                    providerType: provider.type as ProviderType,
                    providerIcon: provider.icon,
                    capabilities: model.capabilities,
                });
            }
        }

        if (normalizedValue && !options.some(option => option.value === normalizedValue)) {
            options.push({
                value: normalizedValue,
                label: extractModelId(normalizedValue),
                modelId: extractModelId(normalizedValue),
                providerName: t('settings.agents.unavailableModelGroup', 'Unavailable'),
            });
        }

        return options;
    }, [allProviderModels, defaultsGroupLabel, inheritLabel, normalizedValue, providers, t]);

    const effectiveValue = normalizedValue || INHERITED_MODEL_VALUE;
    const isLoading = isProvidersLoading || isLoadingModels;

    if (isLoading && modelOptions.length === 1) {
        return (
            <Button variant="outline" className="w-full justify-start font-normal" disabled>
                <Loader2 className="h-4 w-4 animate-spin" />
                <span className="text-muted-foreground">{t('common.loading')}</span>
            </Button>
        );
    }

    return (
        <SafePromptInputModelCombobox
            value={effectiveValue}
            onValueChange={nextValue => onChange(nextValue === INHERITED_MODEL_VALUE ? undefined : nextValue)}
            models={modelOptions}
            placeholder={inheritLabel}
            searchPlaceholder={t('settings.agents.searchModels', 'Search models...')}
            emptyText={t('settings.agents.noModels', 'No models found')}
            showLabel
            disabled={isLoading}
            className={SETTINGS_COMBOBOX_CLASSNAME}
        />
    );
}
