import { useMemo } from 'react';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select';
import { Button } from '@/components/ui/button';
import { useProviders, useModels, useI18n } from '@/hooks';
import { AlertCircle, Settings } from 'lucide-react';
import type { ModelWithProvider } from '@/types';
import { getAutoDetectedToolModel } from '@/lib/toolModel';

interface ToolModelSelectorProps {
    value?: string;
    onChange: (value: string | undefined) => void;
    placeholder?: string;
    showProviderGuide?: boolean;
    onNavigateToProviders?: () => void;
}

export function ToolModelSelector({ value, onChange, placeholder, showProviderGuide = true, onNavigateToProviders }: ToolModelSelectorProps) {
    const { t } = useI18n();
    const { providers } = useProviders();
    const { models, isLoading } = useModels();

    const hasConfiguredProviders = useMemo(() => {
        return providers.some(p => p.enabled && p.apiKey);
    }, [providers]);

    const autoDetectedModel = useMemo(() => {
        return getAutoDetectedToolModel(providers, models);
    }, [providers, models]);

    // Get effective value (user selection or auto-detected)
    const effectiveValue = value || autoDetectedModel;

    // Group models by provider for display
    const groupedModels = useMemo(() => {
        const groups: Record<string, ModelWithProvider[]> = {};
        for (const model of models) {
            if (!groups[model.providerName]) {
                groups[model.providerName] = [];
            }
            groups[model.providerName].push(model);
        }
        return groups;
    }, [models]);

    // If no providers configured, show guidance
    if (!hasConfiguredProviders && showProviderGuide) {
        return (
            <div className="flex items-start gap-3 p-4 rounded-lg border border-amber-500/30 bg-amber-50/50 dark:bg-amber-950/20">
                <AlertCircle className="h-5 w-5 text-amber-600 dark:text-amber-400 mt-0.5 shrink-0" />
                <div className="flex-1 min-w-0">
                    <p className="text-sm font-medium text-amber-800 dark:text-amber-300">{t('settings.toolModel.noProviders')}</p>
                    <p className="text-xs text-amber-600 dark:text-amber-400 mt-1">{t('settings.toolModel.noProvidersDesc')}</p>
                    {onNavigateToProviders && (
                        <Button
                            variant="outline"
                            size="sm"
                            className="mt-3 border-amber-500/50 text-amber-700 dark:text-amber-300 hover:bg-amber-100 dark:hover:bg-amber-900/30"
                            onClick={onNavigateToProviders}
                        >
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
            <Select value={effectiveValue || ''} onValueChange={v => onChange(v || undefined)} disabled={isLoading || models.length === 0}>
                <SelectTrigger className="w-full">
                    <SelectValue placeholder={placeholder || t('settings.toolModel.selectModel')}>
                        {effectiveValue ? (
                            <span className="flex items-center gap-2">
                                <span className="truncate">{effectiveValue.split(':')[1] || effectiveValue}</span>
                                {!value && autoDetectedModel && (
                                    <span className="text-xs text-muted-foreground shrink-0">({t('settings.toolModel.autoDetected')})</span>
                                )}
                            </span>
                        ) : (
                            placeholder || t('settings.toolModel.selectModel')
                        )}
                    </SelectValue>
                </SelectTrigger>
                <SelectContent>
                    {Object.entries(groupedModels).map(([providerName, providerModels]) => (
                        <div key={providerName}>
                            <div className="px-2 py-1.5 text-xs font-semibold text-muted-foreground">{providerName}</div>
                            {providerModels.map(model => {
                                const modelValue = `${model.providerId}:${model.id}`;
                                const isAutoDetected = modelValue === autoDetectedModel;
                                return (
                                    <SelectItem key={modelValue} value={modelValue}>
                                        <span className="flex items-center gap-2">
                                            <span className="font-mono text-sm">{model.id}</span>
                                            {isAutoDetected && <span className="text-xs text-primary shrink-0">({t('settings.toolModel.recommended')})</span>}
                                        </span>
                                    </SelectItem>
                                );
                            })}
                        </div>
                    ))}
                </SelectContent>
            </Select>
            {!value && autoDetectedModel && <p className="text-xs text-muted-foreground">{t('settings.toolModel.autoDetectedDesc')}</p>}
        </div>
    );
}
