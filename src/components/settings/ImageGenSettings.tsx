import useSWR from 'swr';
import { Loader2 } from 'lucide-react';
import { Card } from '@/components/ui/card';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select';
import { AppSettings } from '@/types';
import { useI18n } from '@/hooks';
import { apiClient } from '@/services';

const AUTO = '__auto__';

interface ImageGenSettingsProps {
    settings: AppSettings;
    onUpdate: (updates: Partial<AppSettings>) => void;
}

export function ImageGenSettings({ settings, onUpdate }: ImageGenSettingsProps) {
    const { t } = useI18n();
    const current = settings.imageGen?.model || '';

    const { data, error, isLoading } = useSWR(['image-models'], () => apiClient.getImageModels(), {
        revalidateOnFocus: false,
        dedupingInterval: 30000,
    });
    const models = data?.models ?? [];
    const best = data?.best ?? null;
    const noProvider = data?.error === 'no-google-provider';

    const handleChange = (value: string) => {
        onUpdate({ imageGen: { ...settings.imageGen, model: value === AUTO ? '' : value } });
    };

    return (
        <div className="space-y-6">
            <Card className="p-6">
                <h3 className="text-lg font-medium mb-4">{t('settings.imageGen.title')}</h3>
                <div className="space-y-4">
                    <div>
                        <label className="block text-sm font-medium mb-2">{t('settings.imageGen.model')}</label>
                        <Select value={current || AUTO} onValueChange={handleChange}>
                            <SelectTrigger className="w-full">
                                <SelectValue />
                            </SelectTrigger>
                            <SelectContent>
                                <SelectItem value={AUTO}>{t('settings.imageGen.auto') + (best ? ` · ${best}` : '')}</SelectItem>
                                {models.map(m => (
                                    <SelectItem key={m} value={m}>
                                        {m}
                                    </SelectItem>
                                ))}
                            </SelectContent>
                        </Select>

                        {isLoading && (
                            <p className="text-xs text-muted-foreground mt-2 flex items-center gap-1.5">
                                <Loader2 className="size-3 animate-spin" />
                                {t('settings.imageGen.loading')}
                            </p>
                        )}
                        {noProvider && <p className="text-xs text-destructive mt-2">{t('settings.imageGen.noProvider')}</p>}
                        {error && !noProvider && <p className="text-xs text-destructive mt-2">{t('settings.imageGen.loadError')}</p>}
                        {current && models.length > 0 && !models.some(m => m === current || m.includes(current)) && (
                            <p className="text-xs text-amber-500 mt-2">{`${t('settings.imageGen.unavailable')} ${current}`}</p>
                        )}
                        <p className="text-xs text-muted-foreground mt-2">{t('settings.imageGen.description')}</p>
                    </div>
                </div>
            </Card>
        </div>
    );
}
