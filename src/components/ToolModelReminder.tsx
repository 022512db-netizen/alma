import { useMemo } from 'react';
import { AlertCircle, X } from 'lucide-react';
import { useI18n, useSettings, useProviders, useModels } from '@/hooks';
import { Button } from '@/components/ui/button';
import { getAutoDetectedToolModel } from '@/lib/toolModel';

interface ToolModelReminderProps {
    onConfigure?: () => void;
    onDismiss?: () => void;
}

export function ToolModelReminder({ onConfigure, onDismiss }: ToolModelReminderProps) {
    const { t } = useI18n();
    const { settings } = useSettings();
    const { providers } = useProviders();
    const { models } = useModels();

    // Check if tool model is configured (either manually set or auto-detected)
    const isToolModelConfigured = useMemo(() => {
        // If user manually set a tool model, it's configured
        if (settings?.toolModel?.model) {
            return true;
        }

        // Check if we can auto-detect a tool model
        const autoDetected = getAutoDetectedToolModel(providers, models);
        return !!autoDetected;
    }, [settings?.toolModel?.model, providers, models]);

    // Don't show reminder if tool model is configured
    if (isToolModelConfigured) {
        return null;
    }

    // Don't show if there are no providers at all (they'll see the "no providers" message elsewhere)
    if (providers.length === 0) {
        return null;
    }

    return (
        <div className="fixed bottom-4 right-4 z-50 max-w-sm animate-in fade-in slide-in-from-bottom-2 duration-300">
            <div className="flex items-start gap-3 p-4 rounded-lg border border-amber-500/30 bg-amber-50 dark:bg-amber-950/80 shadow-lg backdrop-blur-sm">
                <AlertCircle className="h-5 w-5 text-amber-600 dark:text-amber-400 mt-0.5 shrink-0" />
                <div className="flex-1 min-w-0">
                    <p className="text-sm font-medium text-amber-800 dark:text-amber-200">{t('settings.toolModel.notConfigured')}</p>
                    <p className="text-xs text-amber-600 dark:text-amber-400 mt-1">{t('settings.toolModel.notConfiguredDesc')}</p>
                    <Button
                        variant="outline"
                        size="sm"
                        className="mt-3 border-amber-500/50 text-amber-700 dark:text-amber-200 hover:bg-amber-100 dark:hover:bg-amber-900/50"
                        onClick={onConfigure}
                    >
                        {t('settings.toolModel.configure')}
                    </Button>
                </div>
                {onDismiss && (
                    <Button
                        variant="ghost"
                        size="sm"
                        className="h-6 w-6 p-0 text-amber-600 dark:text-amber-400 hover:text-amber-800 dark:hover:text-amber-200 hover:bg-amber-100 dark:hover:bg-amber-900/50"
                        onClick={onDismiss}
                    >
                        <X className="h-4 w-4" />
                    </Button>
                )}
            </div>
        </div>
    );
}
