/* eslint-disable @typescript-eslint/no-explicit-any */
import { Card } from '@/components/ui/card';
import { Button } from '@/components/ui/button';
import { AppSettings } from '@/lib/settings';
import { useI18n } from '@/lib/useI18n';

interface AdvancedSettingsProps {
    settings: AppSettings;
    onUpdate: (updates: Partial<AppSettings>) => void;
}

export function AdvancedSettings({ settings, onUpdate }: AdvancedSettingsProps) {
    const { t } = useI18n();
    const handleAdvancedUpdate = (field: keyof AppSettings['advanced'], value: boolean | string | undefined) => {
        onUpdate({
            advanced: {
                ...settings.advanced,
                [field]: value,
            },
        });
    };

    const handleOpenDevTools = () => {
        // Call Electron's developer tools
        if (typeof window !== 'undefined' && (window as any).electronAPI) {
            // Assume we have this API
            // window.electronAPI.openDevTools();
        }
        alert(t('settings.advanced.devToolsNotImplemented'));
    };

    const handleReloadApp = () => {
        if (confirm(t('settings.advanced.restartConfirm'))) {
            window.location.reload();
        }
    };

    const handleResetAppData = () => {
        if (confirm(t('settings.advanced.resetDataConfirm'))) {
            localStorage.removeItem('app-settings');
            window.location.reload();
        }
    };

    return (
        <div className="space-y-6">
            {/* Experimental Features */}
            <Card className="p-6">
                <h3 className="text-lg font-medium mb-4">{t('settings.advanced.experimentalFeatures')}</h3>
                <div className="space-y-4">
                    <div className="bg-yellow-50 border border-yellow-200 rounded-md p-3 mb-4">
                        <p className="text-sm text-yellow-800">{t('settings.advanced.experimentalFeaturesWarning')}</p>
                    </div>

                    <label className="flex items-center gap-3">
                        <input
                            type="checkbox"
                            checked={settings.advanced.enableExperimentalFeatures}
                            onChange={e => handleAdvancedUpdate('enableExperimentalFeatures', e.target.checked)}
                            className="w-4 h-4 text-blue-600 border-gray-300 rounded focus:ring-blue-500"
                        />
                        <span className="text-sm font-medium">{t('settings.advanced.enableExperimentalFeatures')}</span>
                    </label>
                    <p className="text-xs text-gray-500 ml-7">{t('settings.advanced.enableExperimentalFeaturesDesc')}</p>
                </div>
            </Card>

            {/* Developer Options */}
            <Card className="p-6">
                <h3 className="text-lg font-medium mb-4">{t('settings.advanced.developerOptions')}</h3>
                <div className="space-y-4">
                    <label className="flex items-center gap-3">
                        <input
                            type="checkbox"
                            checked={settings.advanced.debugMode}
                            onChange={e => handleAdvancedUpdate('debugMode', e.target.checked)}
                            className="w-4 h-4 text-blue-600 border-gray-300 rounded focus:ring-blue-500"
                        />
                        <span className="text-sm font-medium">{t('settings.advanced.debugMode')}</span>
                    </label>
                    <p className="text-xs text-gray-500 ml-7">{t('settings.advanced.debugModeDesc')}</p>

                    <label className="flex items-center gap-3">
                        <input
                            type="checkbox"
                            checked={settings.advanced.developerMode}
                            onChange={e => handleAdvancedUpdate('developerMode', e.target.checked)}
                            className="w-4 h-4 text-blue-600 border-gray-300 rounded focus:ring-blue-500"
                        />
                        <span className="text-sm font-medium">{t('settings.advanced.developerMode')}</span>
                    </label>
                    <p className="text-xs text-gray-500 ml-7">{t('settings.advanced.developerModeDesc')}</p>

                    {(settings.advanced.debugMode || settings.advanced.developerMode) && (
                        <div className="border-l-2 border-blue-200 pl-4 ml-2">
                            <Button variant="outline" size="sm" onClick={handleOpenDevTools}>
                                {t('settings.advanced.openDevTools')}
                            </Button>
                        </div>
                    )}
                </div>
            </Card>

            {/* Custom Styles */}
            <Card className="p-6">
                <h3 className="text-lg font-medium mb-4">{t('settings.advanced.customStyles')}</h3>
                <div className="space-y-4">
                    <div>
                        <label className="block text-sm font-medium mb-2">{t('settings.advanced.customCss')}</label>
                        <textarea
                            value={settings.advanced.customCss || ''}
                            onChange={e => handleAdvancedUpdate('customCss', e.target.value || undefined)}
                            placeholder={t('settings.advanced.customCssPlaceholder')}
                            rows={6}
                            className="w-full px-3 py-2 border border-gray-300 rounded-md focus:ring-2 focus:ring-blue-500 focus:border-transparent font-mono text-sm"
                        />
                        <p className="text-xs text-gray-500 mt-1">{t('settings.advanced.customCssDesc')}</p>
                    </div>

                    <div>
                        <label className="block text-sm font-medium mb-2">{t('settings.advanced.customJs')}</label>
                        <textarea
                            value={settings.advanced.customJs || ''}
                            onChange={e => handleAdvancedUpdate('customJs', e.target.value || undefined)}
                            placeholder={t('settings.advanced.customJsPlaceholder')}
                            rows={6}
                            className="w-full px-3 py-2 border border-gray-300 rounded-md focus:ring-2 focus:ring-blue-500 focus:border-transparent font-mono text-sm"
                        />
                        <p className="text-xs text-gray-500 mt-1">{t('settings.advanced.customJsDesc')}</p>
                        <div className="bg-red-50 border border-red-200 rounded-md p-2 mt-2">
                            <p className="text-xs text-red-600">{t('settings.advanced.customJsWarning')}</p>
                        </div>
                    </div>
                </div>
            </Card>

            {/* Application Management */}
            <Card className="p-6">
                <h3 className="text-lg font-medium mb-4">{t('settings.advanced.applicationManagement')}</h3>
                <div className="space-y-4">
                    <div className="grid grid-cols-2 gap-4">
                        <Button variant="outline" onClick={handleReloadApp}>
                            {t('settings.advanced.restartApplication')}
                        </Button>
                        <Button variant="outline" onClick={handleResetAppData}>
                            {t('settings.advanced.resetApplicationData')}
                        </Button>
                    </div>

                    <div className="pt-4 border-t border-gray-200">
                        <h4 className="text-sm font-medium mb-2">{t('settings.advanced.applicationInfo')}</h4>
                        <div className="space-y-1 text-xs text-gray-600">
                            <div>{t('settings.advanced.version')}</div>
                            <div>
                                {t('settings.advanced.buildTime')} {new Date().toLocaleDateString()}
                            </div>
                            <div>{t('settings.advanced.electron')}</div>
                            <div>
                                {t('settings.advanced.nodejs')} {process.versions?.node || t('settings.advanced.unknown')}
                            </div>
                            <div>
                                {t('settings.advanced.chrome')} {process.versions?.chrome || t('settings.advanced.unknown')}
                            </div>
                        </div>
                    </div>
                </div>
            </Card>

            {/* Performance Monitoring */}
            <Card className="p-6">
                <h3 className="text-lg font-medium mb-4">{t('settings.advanced.performanceMonitoring')}</h3>
                <div className="space-y-4">
                    <div className="grid grid-cols-2 gap-4 text-sm">
                        <div>
                            <div className="font-medium">{t('settings.advanced.memoryUsage')}</div>
                            <div className="text-gray-600">
                                {typeof performance !== 'undefined' && (performance as any).memory
                                    ? `${Math.round((performance as any).memory.usedJSHeapSize / 1024 / 1024)}MB`
                                    : 'N/A'}
                            </div>
                        </div>
                        <div>
                            <div className="font-medium">{t('settings.advanced.runtime')}</div>
                            <div className="text-gray-600">
                                {Math.round(performance.now() / 1000 / 60)} {t('settings.advanced.runtimeMinutes')}
                            </div>
                        </div>
                    </div>

                    <Button variant="outline" size="sm">
                        {t('settings.advanced.viewDetailedPerformanceReport')}
                    </Button>
                </div>
            </Card>
        </div>
    );
}
