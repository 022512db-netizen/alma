import { Card } from '@/components/ui/card';
import { Button } from '@/components/ui/button';
import { useI18n } from '@/hooks';

export function WebSearchSettings() {
    const { t } = useI18n();

    return (
        <div className="space-y-6">
            {/* Google Settings */}
            <Card className="p-6">
                <h3 className="text-lg font-medium mb-4">{t('settings.webSearch.googleSettings')}</h3>
                <div className="space-y-4">
                    <p className="text-sm text-muted-foreground">{t('settings.webSearch.googleSettingsDesc')}</p>
                    <Button variant="outline" onClick={() => window.webSearch?.openDebugWindow()}>
                        {t('settings.webSearch.openGoogleSettings')}
                    </Button>
                </div>
            </Card>
        </div>
    );
}
