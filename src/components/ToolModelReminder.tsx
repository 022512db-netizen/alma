import { AlertCircle, X } from 'lucide-react';
import { useI18n, useToolModel } from '@/hooks';
import { Button } from '@/components/ui/button';

interface ToolModelReminderProps {
    onConfigure?: () => void;
    onDismiss?: () => void;
}

export function ToolModelReminder({ onConfigure, onDismiss }: ToolModelReminderProps) {
    const { t } = useI18n();
    const { toolModel, isLoading } = useToolModel();

    // Don't show while data is still loading
    if (isLoading) {
        return null;
    }

    // Don't show reminder if tool model is configured (either manually or auto-detected)
    if (toolModel) {
        return null;
    }

    return (
        <div className="fixed bottom-4 right-4 z-50 max-w-sm animate-in fade-in slide-in-from-bottom-2 duration-300">
            <div className="flex items-start gap-3 p-4 rounded-xl border border-primary/20 bg-card/95 backdrop-blur-md">
                <div className="flex h-8 w-8 items-center justify-center rounded-full bg-primary/10">
                    <AlertCircle className="h-4 w-4 text-primary" />
                </div>
                <div className="flex-1 min-w-0">
                    <p className="text-sm font-medium text-foreground">{t('settings.toolModel.notConfigured')}</p>
                    <p className="text-xs text-muted-foreground mt-1">{t('settings.toolModel.notConfiguredDesc')}</p>
                    <Button
                        variant="outline"
                        size="sm"
                        className="mt-3 border-primary/30 text-primary hover:bg-primary/10 hover:text-primary"
                        onClick={onConfigure}
                    >
                        {t('settings.toolModel.configure')}
                    </Button>
                </div>
                {onDismiss && (
                    <Button variant="ghost" size="sm" className="h-6 w-6 p-0 text-muted-foreground hover:text-foreground hover:bg-muted" onClick={onDismiss}>
                        <X className="h-4 w-4" />
                    </Button>
                )}
            </div>
        </div>
    );
}
