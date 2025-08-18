import { Card } from '@/components/ui/card';
import { AppSettings } from '@/lib/settings';
import { useI18n } from '@/lib/useI18n';

interface UISettingsProps {
    settings: AppSettings;
    onUpdate: (updates: Partial<AppSettings>) => void;
}

export function UISettings({ settings, onUpdate }: UISettingsProps) {
    const { t } = useI18n();
    const handleUIUpdate = (field: keyof AppSettings['ui'], value: string | number | boolean) => {
        onUpdate({
            ui: {
                ...settings.ui,
                [field]: value,
            },
        });
    };

    return (
        <div className="space-y-6">
            {/* Font Settings */}
            <Card className="p-6">
                <h3 className="text-lg font-medium mb-4">{t('settings.ui.fontSettings')}</h3>
                <div className="space-y-4">
                    <div>
                        <label className="block text-sm font-medium mb-2">{t('settings.ui.fontSize')}</label>
                        <div className="grid grid-cols-3 gap-3">
                            {[
                                { value: 'small', label: t('settings.ui.small'), size: '12px' },
                                { value: 'medium', label: t('settings.ui.medium'), size: '14px' },
                                { value: 'large', label: t('settings.ui.large'), size: '16px' },
                            ].map(size => (
                                <button
                                    key={size.value}
                                    onClick={() => handleUIUpdate('fontSize', size.value)}
                                    className={`p-3 border rounded-lg text-center transition-all ${
                                        settings.ui.fontSize === size.value
                                            ? 'border-blue-500 bg-blue-50 text-blue-700'
                                            : 'border-gray-200 hover:border-gray-300'
                                    }`}
                                    style={{ fontSize: size.size }}
                                >
                                    <div className="font-medium">{size.label}</div>
                                    <div className="text-xs text-gray-500 mt-1">{size.size}</div>
                                </button>
                            ))}
                        </div>
                    </div>
                </div>
            </Card>

            {/* Layout Settings */}
            <Card className="p-6">
                <h3 className="text-lg font-medium mb-4">{t('settings.ui.layoutSettings')}</h3>
                <div className="space-y-4">
                    <div>
                        <label className="block text-sm font-medium mb-2">{t('settings.ui.interfaceDensity')}</label>
                        <div className="grid grid-cols-3 gap-3">
                            {[
                                { value: 'compact', label: t('settings.ui.compact'), desc: t('settings.ui.compactDesc') },
                                { value: 'comfortable', label: t('settings.ui.comfortable'), desc: t('settings.ui.comfortableDesc') },
                                { value: 'spacious', label: t('settings.ui.spacious'), desc: t('settings.ui.spaciousDesc') },
                            ].map(density => (
                                <button
                                    key={density.value}
                                    onClick={() => handleUIUpdate('density', density.value)}
                                    className={`p-3 border rounded-lg text-center transition-all ${
                                        settings.ui.density === density.value
                                            ? 'border-blue-500 bg-blue-50 text-blue-700'
                                            : 'border-gray-200 hover:border-gray-300'
                                    }`}
                                >
                                    <div className="font-medium">{density.label}</div>
                                    <div className="text-xs text-gray-500 mt-1">{density.desc}</div>
                                </button>
                            ))}
                        </div>
                    </div>

                    <div>
                        <label className="block text-sm font-medium mb-2">
                            {t('settings.ui.sidebarWidth')}: {settings.ui.sidebarWidth}px
                        </label>
                        <input
                            type="range"
                            min="200"
                            max="400"
                            step="10"
                            value={settings.ui.sidebarWidth}
                            onChange={e => handleUIUpdate('sidebarWidth', parseInt(e.target.value))}
                            className="w-full"
                        />
                        <div className="flex justify-between text-xs text-gray-500 mt-1">
                            <span>200px</span>
                            <span>300px</span>
                            <span>400px</span>
                        </div>
                    </div>
                </div>
            </Card>

            {/* Editor Settings */}
            <Card className="p-6">
                <h3 className="text-lg font-medium mb-4">{t('settings.ui.editorSettings')}</h3>
                <div className="space-y-4">
                    <label className="flex items-center gap-3">
                        <input
                            type="checkbox"
                            checked={settings.ui.showLineNumbers}
                            onChange={e => handleUIUpdate('showLineNumbers', e.target.checked)}
                            className="w-4 h-4 text-blue-600 border-gray-300 rounded focus:ring-blue-500"
                        />
                        <span className="text-sm font-medium">{t('settings.ui.showLineNumbers')}</span>
                    </label>
                    <p className="text-xs text-gray-500 ml-7">{t('settings.ui.showLineNumbersDesc')}</p>

                    <label className="flex items-center gap-3">
                        <input
                            type="checkbox"
                            checked={settings.ui.wordWrap}
                            onChange={e => handleUIUpdate('wordWrap', e.target.checked)}
                            className="w-4 h-4 text-blue-600 border-gray-300 rounded focus:ring-blue-500"
                        />
                        <span className="text-sm font-medium">{t('settings.ui.wordWrap')}</span>
                    </label>
                    <p className="text-xs text-gray-500 ml-7">{t('settings.ui.wordWrapDesc')}</p>

                    <label className="flex items-center gap-3">
                        <input
                            type="checkbox"
                            checked={settings.ui.showMinimap}
                            onChange={e => handleUIUpdate('showMinimap', e.target.checked)}
                            className="w-4 h-4 text-blue-600 border-gray-300 rounded focus:ring-blue-500"
                        />
                        <span className="text-sm font-medium">{t('settings.ui.showMinimap')}</span>
                    </label>
                    <p className="text-xs text-gray-500 ml-7">{t('settings.ui.showMinimapDesc')}</p>
                </div>
            </Card>
        </div>
    );
}
