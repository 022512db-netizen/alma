import { Card } from '@/components/ui/card';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select';
import { AppSettings } from '@/lib/settings';
import { LaptopMinimal, Moon, Sun } from 'lucide-react';
import { useI18n } from '@/lib/useI18n';

interface GeneralSettingsProps {
    settings: AppSettings;
    onUpdate: (updates: Partial<AppSettings>) => void;
}

export function GeneralSettings({ settings, onUpdate }: GeneralSettingsProps) {
    const { t, changeLanguage, getCurrentLanguage, getSupportedLanguages } = useI18n();

    const handleGeneralUpdate = (field: keyof AppSettings['general'], value: string | boolean | number) => {
        onUpdate({
            general: {
                ...settings.general,
                [field]: value,
            },
        });
    };

    const handleLanguageChange = (language: string) => {
        changeLanguage(language);
        handleGeneralUpdate('language', language);
    };

    return (
        <div className="space-y-6">
            {/* Language Settings */}
            <Card className="p-6">
                <h3 className="text-lg font-medium mb-4">{t('settings.language')}</h3>
                <div className="space-y-4">
                    <div>
                        <label className="block text-sm font-medium mb-2">{t('settings.language')}</label>
                        <Select value={getCurrentLanguage()} onValueChange={handleLanguageChange}>
                            <SelectTrigger className="w-full">
                                <SelectValue />
                            </SelectTrigger>
                            <SelectContent>
                                {getSupportedLanguages().map(lang => (
                                    <SelectItem key={lang.code} value={lang.code}>
                                        {lang.name}
                                    </SelectItem>
                                ))}
                            </SelectContent>
                        </Select>
                    </div>
                </div>
            </Card>

            {/* Appearance Settings */}
            <Card className="p-6">
                <h3 className="text-lg font-medium mb-4">{t('settings.ui.title')}</h3>
                <div className="space-y-4">
                    <div>
                        <label className="block text-sm font-medium mb-2">{t('settings.theme')}</label>
                        <div className="grid grid-cols-3 gap-3">
                            {[
                                { value: 'light', label: t('settings.appearance.light'), icon: <Sun size={24} /> },
                                { value: 'dark', label: t('settings.appearance.dark'), icon: <Moon size={24} /> },
                                { value: 'system', label: t('settings.appearance.system'), icon: <LaptopMinimal size={24} /> },
                            ].map(theme => (
                                <button
                                    key={theme.value}
                                    onClick={() => handleGeneralUpdate('theme', theme.value)}
                                    className={`flex flex-col items-center justify-center p-3 gap-1 border rounded-lg text-center transition-all ${
                                        settings.general.theme === theme.value
                                            ? 'border-seiji-500 bg-seiji-50 text-seiji-700'
                                            : 'border-gray-200 hover:border-gray-300'
                                    }`}
                                >
                                    <div className="text-2xl mb-1">{theme.icon}</div>
                                    <div className="text-sm font-medium">{theme.label}</div>
                                </button>
                            ))}
                        </div>
                    </div>
                </div>
            </Card>

            {/* Startup Settings */}
            <Card className="p-6">
                <h3 className="text-lg font-medium mb-4">{t('settings.startup.title')}</h3>
                <div className="space-y-4">
                    <label className="flex items-center gap-3">
                        <input
                            type="checkbox"
                            checked={settings.general.autoStart}
                            onChange={e => handleGeneralUpdate('autoStart', e.target.checked)}
                            className="w-4 h-4 text-blue-600 border-gray-300 rounded focus:ring-blue-500"
                        />
                        <span className="text-sm font-medium">{t('settings.startup.autoStart')}</span>
                    </label>

                    <label className="flex items-center gap-3">
                        <input
                            type="checkbox"
                            checked={settings.general.startMinimized}
                            onChange={e => handleGeneralUpdate('startMinimized', e.target.checked)}
                            className="w-4 h-4 text-blue-600 border-gray-300 rounded focus:ring-blue-500"
                        />
                        <span className="text-sm font-medium">{t('settings.startup.startMinimized')}</span>
                    </label>
                </div>
            </Card>

            {/* Window Behavior */}
            <Card className="p-6">
                <h3 className="text-lg font-medium mb-4">{t('settings.window.title')}</h3>
                <div className="space-y-4">
                    <label className="flex items-center gap-3">
                        <input
                            type="checkbox"
                            checked={settings.general.minimizeToTray}
                            onChange={e => handleGeneralUpdate('minimizeToTray', e.target.checked)}
                            className="w-4 h-4 text-blue-600 border-gray-300 rounded focus:ring-blue-500"
                        />
                        <span className="text-sm font-medium">{t('settings.window.minimizeToTray')}</span>
                    </label>

                    <label className="flex items-center gap-3">
                        <input
                            type="checkbox"
                            checked={settings.general.closeToTray}
                            onChange={e => handleGeneralUpdate('closeToTray', e.target.checked)}
                            className="w-4 h-4 text-blue-600 border-gray-300 rounded focus:ring-blue-500"
                        />
                        <span className="text-sm font-medium">{t('settings.window.closeToTray')}</span>
                    </label>
                </div>
                <p className="text-xs text-gray-500 mt-2">{t('settings.window.trayDescription')}</p>
            </Card>
        </div>
    );
}
