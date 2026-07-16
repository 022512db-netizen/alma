import { useState } from 'react';
import { Card } from '@/components/ui/card';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select';
import { Switch } from '@/components/ui/switch';
import { AppSettings } from '@/types';
import { useI18n } from '@/hooks';
import { Upload, Download, Trash2, CheckCircle2, AlertCircle } from 'lucide-react';

interface WebSearchSettingsProps {
    settings: AppSettings;
    onUpdate: (updates: Partial<AppSettings>) => void;
}

type CookieStatus = 'idle' | 'loading' | 'success' | 'error';

export function WebSearchSettings({ settings, onUpdate }: WebSearchSettingsProps) {
    const { t } = useI18n();
    const currentEngine = settings.webSearch?.engine || 'google';
    const [webFetchUrl, setWebFetchUrl] = useState('https://');
    const [cookieStatus, setCookieStatus] = useState<CookieStatus>('idle');
    const [cookieMessage, setCookieMessage] = useState<string>('');

    const showStatus = (status: CookieStatus, message: string) => {
        setCookieStatus(status);
        setCookieMessage(message);
        if (status === 'success' || status === 'error') {
            setTimeout(() => {
                setCookieStatus('idle');
                setCookieMessage('');
            }, 3000);
        }
    };

    const handleExportCookies = async () => {
        setCookieStatus('loading');
        setCookieMessage('');
        try {
            const result = await window.webSearch?.exportXiaohongshuCookies();
            if (result?.success && result.cookies) {
                const cookiesJson = JSON.stringify(result.cookies, null, 2);
                await window.electronClipboard?.writeText(cookiesJson);
                showStatus('success', t('settings.webSearch.cookieExportSuccess', { count: result.cookies.length }));
            } else {
                showStatus('error', result?.error || t('settings.webSearch.cookieExportError'));
            }
        } catch (error) {
            showStatus('error', String(error));
        }
    };

    const handleImportCookies = async () => {
        setCookieStatus('loading');
        setCookieMessage('');
        try {
            const cookiesJson = await window.electronClipboard?.readText();
            if (!cookiesJson?.trim()) {
                showStatus('error', t('settings.webSearch.cookieImportEmpty'));
                return;
            }
            const result = await window.webSearch?.importXiaohongshuCookies(cookiesJson);
            if (result?.success) {
                showStatus('success', t('settings.webSearch.cookieImportSuccess', { count: result.importedCount }));
            } else {
                showStatus('error', result?.error || t('settings.webSearch.cookieImportError'));
            }
        } catch (error) {
            showStatus('error', String(error));
        }
    };

    const handleClearCookies = async () => {
        setCookieStatus('loading');
        setCookieMessage('');
        try {
            const result = await window.webSearch?.clearXiaohongshuCookies();
            if (result?.success) {
                showStatus('success', t('settings.webSearch.cookieClearSuccess', { count: result.clearedCount }));
            } else {
                showStatus('error', result?.error || t('settings.webSearch.cookieClearError'));
            }
        } catch (error) {
            showStatus('error', String(error));
        }
    };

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
            {/* Visible Agent Browsing */}
            <Card className="p-6">
                <div className="flex items-start justify-between gap-4">
                    <div className="flex-1">
                        <h3 className="text-lg font-medium mb-1 text-left">{t('settings.webSearch.visibleBrowsing')}</h3>
                        <p className="text-sm text-muted-foreground text-left">{t('settings.webSearch.visibleBrowsingDesc')}</p>
                    </div>
                    <Switch checked={settings.visibleAgentBrowsing === true} onCheckedChange={checked => onUpdate({ visibleAgentBrowsing: checked })} />
                </div>
            </Card>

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

                    {/* Cookie Import/Export Section */}
                    <div className="border-t pt-4 mt-4">
                        <h4 className="text-sm font-medium mb-2">{t('settings.webSearch.cookieManagement')}</h4>
                        <p className="text-xs text-muted-foreground mb-3">{t('settings.webSearch.cookieManagementDesc')}</p>
                        <div className="flex flex-wrap gap-2">
                            <Button variant="outline" size="sm" onClick={handleExportCookies} disabled={cookieStatus === 'loading'}>
                                <Download className="w-4 h-4 mr-1.5" />
                                {t('settings.webSearch.exportCookies')}
                            </Button>
                            <Button variant="outline" size="sm" onClick={handleImportCookies} disabled={cookieStatus === 'loading'}>
                                <Upload className="w-4 h-4 mr-1.5" />
                                {t('settings.webSearch.importCookies')}
                            </Button>
                            <Button
                                variant="outline"
                                size="sm"
                                onClick={handleClearCookies}
                                disabled={cookieStatus === 'loading'}
                                className="border-destructive text-destructive hover:bg-destructive hover:text-white"
                            >
                                <Trash2 className="w-4 h-4 mr-1.5" />
                                {t('settings.webSearch.clearCookies')}
                            </Button>
                        </div>
                        {cookieMessage && (
                            <div
                                className={`flex items-center gap-2 mt-3 text-sm ${
                                    cookieStatus === 'success' ? 'text-green-600 dark:text-green-400' : ''
                                } ${cookieStatus === 'error' ? 'text-red-600 dark:text-red-400' : ''}`}
                            >
                                {cookieStatus === 'success' && <CheckCircle2 className="w-4 h-4" />}
                                {cookieStatus === 'error' && <AlertCircle className="w-4 h-4" />}
                                {cookieMessage}
                            </div>
                        )}
                    </div>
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
