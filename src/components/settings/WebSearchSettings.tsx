import { useState } from 'react';
import { Card } from '@/components/ui/card';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select';
import { AppSettings } from '@/types';
import { useI18n } from '@/hooks';

interface WebSearchSettingsProps {
    settings: AppSettings;
    onUpdate: (updates: Partial<AppSettings>) => void;
}

export function WebSearchSettings({ settings, onUpdate }: WebSearchSettingsProps) {
    const { t } = useI18n();
    const currentEngine = settings.webSearch?.engine || 'google';
    const [webFetchUrl, setWebFetchUrl] = useState('https://');

    const handleEngineChange = (engine: 'google' | 'xiaohongshu') => {
        onUpdate({
            webSearch: {
                ...settings.webSearch,
                engine,
            },
        });
    };

    return (
        <div className="space-y-6">
            {/* Search Engine Selection */}
            <Card className="p-6">
                <h3 className="text-lg font-medium mb-4">{t('settings.webSearch.searchEngine')}</h3>
                <div className="space-y-4">
                    <div>
                        <label className="block text-sm font-medium mb-2">{t('settings.webSearch.selectEngine')}</label>
                        <Select value={currentEngine} onValueChange={handleEngineChange}>
                            <SelectTrigger className="w-full">
                                <SelectValue />
                            </SelectTrigger>
                            <SelectContent>
                                <SelectItem value="google">Google</SelectItem>
                                <SelectItem value="xiaohongshu">{t('settings.webSearch.xiaohongshu')}</SelectItem>
                            </SelectContent>
                        </Select>
                        {currentEngine === 'xiaohongshu' && <p className="text-xs text-destructive mt-2">{t('settings.webSearch.xiaohongshuWarning')}</p>}
                        <p className="text-xs text-muted-foreground mt-2">{t('settings.webSearch.engineDescription')}</p>
                    </div>
                </div>
            </Card>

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

            {/* Xiaohongshu Settings */}
            <Card className="p-6">
                <h3 className="text-lg font-medium mb-4">{t('settings.webSearch.xiaohongshuSettings')}</h3>
                <div className="space-y-4">
                    <p className="text-sm text-muted-foreground">{t('settings.webSearch.xiaohongshuSettingsDesc')}</p>
                    <Button variant="outline" onClick={() => window.webSearch?.openXiaohongshuDebugWindow()}>
                        {t('settings.webSearch.openXiaohongshuSettings')}
                    </Button>
                </div>
            </Card>

            {/* WebFetch Browser */}
            <Card className="p-6">
                <h3 className="text-lg font-medium mb-4">{t('settings.webSearch.webFetchBrowser')}</h3>
                <div className="space-y-4">
                    <p className="text-sm text-muted-foreground">{t('settings.webSearch.webFetchBrowserDesc')}</p>
                    <div className="flex gap-2">
                        <Input
                            type="url"
                            value={webFetchUrl}
                            onChange={e => setWebFetchUrl(e.target.value)}
                            placeholder="https://example.com"
                            className="flex-1"
                            onKeyDown={e => {
                                if (e.key === 'Enter') {
                                    window.webFetch?.openBrowser(webFetchUrl);
                                }
                            }}
                        />
                        <Button variant="outline" onClick={() => window.webFetch?.openBrowser(webFetchUrl)}>
                            {t('settings.webSearch.openWebFetchBrowser')}
                        </Button>
                    </div>
                </div>
            </Card>
        </div>
    );
}
