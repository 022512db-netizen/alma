import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card';
import { useI18n } from '@/hooks';
import type { AppSettings } from '@/types';

interface MemorySettingsProps {
    settings: AppSettings;
    onUpdate: (updates: Partial<AppSettings>) => void;
}

export function MemorySettings(props: MemorySettingsProps) {
    void props;
    const { t } = useI18n();

    return (
        <div className="space-y-6">
            <Card>
                <CardHeader>
                    <CardTitle>{t('settings.memory.title')}</CardTitle>
                    <CardDescription>{t('settings.memory.description')}</CardDescription>
                </CardHeader>
                <CardContent className="flex flex-col items-center justify-center py-12">
                    <p className="text-lg text-muted-foreground">{t('settings.memory.comingSoon')}</p>
                </CardContent>
            </Card>
        </div>
    );
}
