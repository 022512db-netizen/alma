import { Card } from '@/components/ui/card';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select';
import { Checkbox } from '@/components/ui/checkbox';
import { AppSettings } from '@/types';
import { LaptopMinimal, Moon, Sun } from 'lucide-react';
import { useI18n } from '@/hooks';
import { useTheme } from '@/contexts/ThemeContext';

interface GeneralSettingsProps {
    settings: AppSettings;
    onUpdate: (updates: Partial<AppSettings>) => void;
}

export function GeneralSettings({ settings, onUpdate }: GeneralSettingsProps) {
    const { t, changeLanguage, getCurrentLanguage, getSupportedLanguages } = useI18n();
    const { theme, setTheme } = useTheme();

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
                            ].map(themeOption => (
                                <button
                                    key={themeOption.value}
                                    onClick={() => setTheme(themeOption.value as 'light' | 'dark' | 'system')}
                                    className={`flex flex-col items-center justify-center p-3 gap-1 border rounded-lg text-center transition-all ${
                                        theme === themeOption.value
                                            ? 'border-seiji-500 bg-seiji-50 text-seiji-700 dark:border-seiji-400 dark:bg-seiji-900 dark:text-seiji-200'
                                            : 'border-gray-200 hover:border-gray-300 dark:border-gray-700 dark:hover:border-gray-600'
                                    }`}
                                >
                                    <div className="text-2xl mb-1">{themeOption.icon}</div>
                                    <div className="text-sm font-medium">{themeOption.label}</div>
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
                        <Checkbox checked={settings.general.autoStart} onCheckedChange={checked => handleGeneralUpdate('autoStart', checked)} />
                        <span className="text-sm font-medium">{t('settings.startup.autoStart')}</span>
                    </label>

                    <label className="flex items-center gap-3">
                        <Checkbox checked={settings.general.startMinimized} onCheckedChange={checked => handleGeneralUpdate('startMinimized', checked)} />
                        <span className="text-sm font-medium">{t('settings.startup.startMinimized')}</span>
                    </label>
                </div>
            </Card>

            {/* Window Behavior */}
            <Card className="p-6">
                <h3 className="text-lg font-medium mb-4">{t('settings.window.title')}</h3>
                <div className="space-y-4">
                    <label className="flex items-center gap-3">
                        <Checkbox checked={settings.general.minimizeToTray} onCheckedChange={checked => handleGeneralUpdate('minimizeToTray', checked)} />
                        <span className="text-sm font-medium">{t('settings.window.minimizeToTray')}</span>
                    </label>

                    <label className="flex items-center gap-3">
                        <Checkbox checked={settings.general.closeToTray} onCheckedChange={checked => handleGeneralUpdate('closeToTray', checked)} />
                        <span className="text-sm font-medium">{t('settings.window.closeToTray')}</span>
                    </label>
                </div>
                <p className="text-xs text-gray-500 mt-2">{t('settings.window.trayDescription')}</p>
            </Card>

            {/* Quick Chat */}
            <Card className="p-6">
                <h3 className="text-lg font-medium mb-4">{t('settings.quickChat.title')}</h3>
                <div className="space-y-4">
                    <label className="flex items-center gap-3">
                        <Checkbox
                            checked={settings.general.quickChatHideOnBlur}
                            onCheckedChange={checked => handleGeneralUpdate('quickChatHideOnBlur', checked)}
                        />
                        <span className="text-sm font-medium">{t('settings.quickChat.hideOnBlur')}</span>
                    </label>
                    <p className="text-xs text-gray-500 ml-7">{t('settings.quickChat.hideOnBlurDesc')}</p>
                </div>
            </Card>
        </div>
    );
}
