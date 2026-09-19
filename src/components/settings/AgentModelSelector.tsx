import { useEffect, useMemo, useState } from 'react';
import { Loader2 } from 'lucide-react';
import { SafePromptInputModelCombobox, type ModelOption } from '@/components/ai-elements/prompt-input';
import { Button } from '@/components/ui/button';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select';
import { type ProviderType } from '@/components/ui/provider-logo';
import { useI18n, useProviders } from '@/hooks';
import { extractModelId } from '@/lib/utils';
import { apiClient, type ModelWithCapabilities } from '@/services';
import { isProviderReady } from '@/lib/provider-constants';
import type { ManagedAgentReasoningEffort } from '@/lib/managedAgents';

interface AgentModelSelectorProps {
    value?: string;
    onChange: (value: string | undefined) => void;
    placeholder?: string;
    /**
     * When both are given, a reasoning-effort select follows the model combobox
     * for models that support reasoning. Unset effort = the provider's default.
     */
    reasoningEffort?: ManagedAgentReasoningEffort;
    onReasoningEffortChange?: (value: ManagedAgentReasoningEffort | undefined) => void;
}

const INHERITED_MODEL_VALUE = '__agent_inherit_parent_model__';
const PROVIDER_DEFAULT_EFFORT_VALUE = '__agent_provider_default_effort__';
const EFFORT_ORDER: ManagedAgentReasoningEffort[] = ['low', 'medium', 'high', 'xhigh', 'max', 'ultra'];
const DEFAULT_EFFORTS: ManagedAgentReasoningEffort[] = ['low', 'medium', 'high', 'xhigh'];
// Effort names are intentionally not localized, matching the composer picker.
const EFFORT_LABEL: Record<ManagedAgentReasoningEffort, string> = {
    off: 'Off',
    low: 'Low',
    medium: 'Medium',
    high: 'High',
    xhigh: 'Extra High',
    max: 'Max',
    ultra: 'Ultra',
};
// Dress the composer's ghost trigger as a settings field: the same border and
// fill as the Select next to it (the component's own `border-none` needs
// `border-solid` to yield), and the label takes the free space instead of
// floating centered between the logo and the chevron.
const SETTINGS_COMBOBOX_CLASSNAME =
    'w-full justify-between h-10 rounded-md border border-solid border-input bg-transparent dark:!bg-input/30 dark:hover:!bg-input/50 !px-3 text-sm hover:!bg-transparent [&>span.truncate]:flex-1 [&>span.truncate]:max-w-none [&>span.truncate]:text-left';

export function AgentModelSelector({ value, onChange, placeholder, reasoningEffort, onReasoningEffortChange }: AgentModelSelectorProps) {
    const { t } = useI18n();
    const { providers, isLoading: isProvidersLoading } = useProviders();

    const [allProviderModels, setAllProviderModels] = useState<Record<string, ModelWithCapabilities[]>>({});
    const [isLoadingModels, setIsLoadingModels] = useState(false);

    useEffect(() => {
        const enabledProviders = providers.filter(isProviderReady);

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
            if (!isProviderReady(provider)) continue;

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

    // The effort select only makes sense for a pinned model that can think; an
    // inherited model runs at whatever the parent conversation chose.
    const selectedOption = normalizedValue ? modelOptions.find(option => option.value === normalizedValue) : undefined;
    const selectedCapabilities = selectedOption?.capabilities as { reasoning?: boolean; reasoningLevels?: unknown } | undefined;
    const showEffort = Boolean(onReasoningEffortChange) && selectedCapabilities?.reasoning === true;
    const availableEfforts = useMemo<ManagedAgentReasoningEffort[]>(() => {
        const raw = selectedCapabilities?.reasoningLevels;
        if (!Array.isArray(raw) || raw.length === 0) return DEFAULT_EFFORTS;
        const set = new Set(raw as string[]);
        const filtered = EFFORT_ORDER.filter(effort => set.has(effort));
        return filtered.length ? filtered : DEFAULT_EFFORTS;
    }, [selectedCapabilities]);
    // A stored effort the current model doesn't offer still needs to be visible
    // (and clearable) rather than silently rendering as "provider default".
    const effortOptions = useMemo<ManagedAgentReasoningEffort[]>(() => {
        const list: ManagedAgentReasoningEffort[] = ['off', ...availableEfforts];
        if (reasoningEffort && !list.includes(reasoningEffort)) list.push(reasoningEffort);
        return list;
    }, [availableEfforts, reasoningEffort]);

    if (isLoading && modelOptions.length === 1) {
        return (
            <Button variant="outline" className="w-full justify-start font-normal" disabled>
                <Loader2 className="h-4 w-4 animate-spin" />
                <span className="text-muted-foreground">{t('common.loading')}</span>
            </Button>
        );
    }

    const combobox = (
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

    if (!showEffort) {
        return combobox;
    }

    // Model and effort form one compound control, like the composer: the model
    // takes the row, the effort sits at its end in a fixed slot.
    return (
        <div className="flex items-center gap-2">
            <div className="min-w-0 flex-1">{combobox}</div>
            <Select
                value={reasoningEffort ?? PROVIDER_DEFAULT_EFFORT_VALUE}
                onValueChange={nextValue =>
                    onReasoningEffortChange?.(nextValue === PROVIDER_DEFAULT_EFFORT_VALUE ? undefined : (nextValue as ManagedAgentReasoningEffort))
                }
            >
                <SelectTrigger className="h-10 w-[150px] shrink-0" aria-label={t('settings.agents.reasoningEffort', 'Reasoning effort')}>
                    <SelectValue />
                </SelectTrigger>
                <SelectContent>
                    <SelectItem value={PROVIDER_DEFAULT_EFFORT_VALUE}>{t('settings.agents.reasoningEffortDefault', 'Provider default')}</SelectItem>
                    {effortOptions.map(effort => (
                        <SelectItem key={effort} value={effort}>
                            {EFFORT_LABEL[effort]}
                        </SelectItem>
                    ))}
                </SelectContent>
            </Select>
        </div>
    );
}
