import { Card } from '@/components/ui/card';
import { Checkbox } from '@/components/ui/checkbox';
import { Slider } from '@/components/ui/slider';
import { AppSettings } from '@/types';
import { useI18n } from '@/hooks';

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
                                            ? 'border-seiji-500 bg-seiji-50 text-seiji-700 dark:border-seiji-400 dark:bg-seiji-900 dark:text-seiji-200'
                                            : 'border-gray-200 hover:border-gray-300 dark:border-gray-700 dark:hover:border-gray-600'
                                    }`}
                                    style={{ fontSize: size.size }}
                                >
                                    <div className="font-medium">{size.label}</div>
                                    <div className="text-xs text-muted-foreground mt-1">{size.size}</div>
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
                                            ? 'border-seiji-500 bg-seiji-50 text-seiji-700 dark:border-seiji-400 dark:bg-seiji-900 dark:text-seiji-200'
                                            : 'border-gray-200 hover:border-gray-300 dark:border-gray-700 dark:hover:border-gray-600'
                                    }`}
                                >
                                    <div className="font-medium">{density.label}</div>
                                    <div className="text-xs text-muted-foreground mt-1">{density.desc}</div>
                                </button>
                            ))}
                        </div>
                    </div>

                    <div>
                        <label className="block text-sm font-medium mb-2">
                            {t('settings.ui.sidebarWidth')}: {settings.ui.sidebarWidth}px
                        </label>
                        <Slider
                            min={200}
                            max={400}
                            step={10}
                            value={[settings.ui.sidebarWidth]}
                            onValueChange={values => handleUIUpdate('sidebarWidth', values[0])}
                            className="w-full"
                        />
                        <div className="flex justify-between text-xs text-muted-foreground mt-1">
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
                        <Checkbox checked={settings.ui.showLineNumbers} onCheckedChange={checked => handleUIUpdate('showLineNumbers', checked)} />
                        <span className="text-sm font-medium">{t('settings.ui.showLineNumbers')}</span>
                    </label>
                    <p className="text-xs text-muted-foreground ml-7">{t('settings.ui.showLineNumbersDesc')}</p>

                    <label className="flex items-center gap-3">
                        <Checkbox checked={settings.ui.wordWrap} onCheckedChange={checked => handleUIUpdate('wordWrap', checked)} />
                        <span className="text-sm font-medium">{t('settings.ui.wordWrap')}</span>
                    </label>
                    <p className="text-xs text-muted-foreground ml-7">{t('settings.ui.wordWrapDesc')}</p>

                    <label className="flex items-center gap-3">
                        <Checkbox checked={settings.ui.showMinimap} onCheckedChange={checked => handleUIUpdate('showMinimap', checked)} />
                        <span className="text-sm font-medium">{t('settings.ui.showMinimap')}</span>
                    </label>
                    <p className="text-xs text-muted-foreground ml-7">{t('settings.ui.showMinimapDesc')}</p>
                </div>
            </Card>
        </div>
    );
}
