import { Card } from '@/components/ui/card';
import { Checkbox } from '@/components/ui/checkbox';
import { Input } from '@/components/ui/input';
import { Slider } from '@/components/ui/slider';
import { AppSettings } from '@/types';
import { useI18n, useTheme } from '@/hooks';
import { LaptopMinimal, Moon, Sun } from 'lucide-react';

interface UISettingsProps {
    settings: AppSettings;
    onUpdate: (updates: Partial<AppSettings>) => void;
}

const FONT_SIZE_MIN = 10;
const FONT_SIZE_MAX = 32;
const DEFAULT_FONT_SIZE = 15;

const TERMINAL_FONT_SIZE_MIN = 8;
const TERMINAL_FONT_SIZE_MAX = 24;
const DEFAULT_TERMINAL_FONT_SIZE = 13;
const DEFAULT_TERMINAL_FONT_FAMILY = 'Menlo, Monaco, "Courier New", monospace';

export function UISettings({ settings, onUpdate }: UISettingsProps) {
    const { t } = useI18n();
    const { theme, setTheme } = useTheme();

    const handleGeneralUpdate = (field: keyof AppSettings['general'], value: string | number | boolean) => {
        onUpdate({
            general: {
                ...settings.general,
                [field]: value,
            },
        });
    };
    const handleUIUpdate = (field: keyof AppSettings['ui'], value: string | number | boolean) => {
        onUpdate({
            ui: {
                ...settings.ui,
                [field]: value,
            },
        });
    };

    const handleTerminalUpdate = (field: keyof AppSettings['terminal'], value: string | number) => {
        onUpdate({
            terminal: {
                ...settings.terminal,
                [field]: value,
            },
        });
    };

    const handleFontSizeChange = (value: string) => {
        const parsed = Number(value);
        if (Number.isNaN(parsed)) {
            return;
        }
        const clamped = Math.min(FONT_SIZE_MAX, Math.max(FONT_SIZE_MIN, parsed));
        handleUIUpdate('fontSize', clamped);
    };

    const fontSizeValue = settings.ui.fontSize ?? DEFAULT_FONT_SIZE;

    const handleTerminalFontSizeChange = (value: string) => {
        const parsed = Number(value);
        if (Number.isNaN(parsed)) {
            return;
        }
        const clamped = Math.min(TERMINAL_FONT_SIZE_MAX, Math.max(TERMINAL_FONT_SIZE_MIN, parsed));
        handleTerminalUpdate('fontSize', clamped);
    };

    const terminalFontFamily = settings.terminal?.fontFamily ?? DEFAULT_TERMINAL_FONT_FAMILY;
    const terminalFontSize = settings.terminal?.fontSize ?? DEFAULT_TERMINAL_FONT_SIZE;

    return (
        <div className="space-y-6">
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
                                    onClick={() => {
                                        const nextTheme = themeOption.value as AppSettings['general']['theme'];
                                        setTheme(nextTheme);
                                        handleGeneralUpdate('theme', nextTheme);
                                    }}
                                    className={`flex flex-col items-center justify-center p-3 gap-1 border rounded-lg text-center transition-all ${
                                        theme === themeOption.value
                                            ? 'border-primary bg-primary/10 text-primary dark:border-primary dark:bg-primary/20 dark:text-primary'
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

            {/* Font Settings */}
            <Card className="p-6">
                <h3 className="text-lg font-medium mb-4">{t('settings.ui.fontSettings')}</h3>
                <div className="space-y-4">
                    <div>
                        <label className="block text-sm font-medium mb-2">{t('settings.ui.fontSize')}</label>
                        <div className="flex items-center gap-3">
                            <Input
                                type="number"
                                min={FONT_SIZE_MIN}
                                max={FONT_SIZE_MAX}
                                step={1}
                                value={fontSizeValue}
                                onChange={event => handleFontSizeChange(event.target.value)}
                                className="w-24"
                            />
                            <span className="text-sm text-muted-foreground">px</span>
                        </div>
                        <p className="text-xs text-muted-foreground mt-2">
                            {FONT_SIZE_MIN} – {FONT_SIZE_MAX} px
                        </p>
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
                                            ? 'border-primary bg-primary/10 text-primary dark:border-primary dark:bg-primary/20 dark:text-primary'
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

            {/* Terminal Settings */}
            <Card className="p-6">
                <h3 className="text-lg font-medium mb-4">{t('settings.ui.terminalSettings')}</h3>
                <div className="space-y-4">
                    <div>
                        <label className="block text-sm font-medium mb-2">{t('settings.ui.terminalFontFamily')}</label>
                        <Input
                            type="text"
                            value={terminalFontFamily}
                            onChange={event => handleTerminalUpdate('fontFamily', event.target.value)}
                            placeholder={DEFAULT_TERMINAL_FONT_FAMILY}
                            className="w-full"
                        />
                        <p className="text-xs text-muted-foreground mt-2">{t('settings.ui.terminalFontFamilyDesc')}</p>
                    </div>

                    <div>
                        <label className="block text-sm font-medium mb-2">{t('settings.ui.terminalFontSize')}</label>
                        <div className="flex items-center gap-3">
                            <Input
                                type="number"
                                min={TERMINAL_FONT_SIZE_MIN}
                                max={TERMINAL_FONT_SIZE_MAX}
                                step={1}
                                value={terminalFontSize}
                                onChange={event => handleTerminalFontSizeChange(event.target.value)}
                                className="w-24"
                            />
                            <span className="text-sm text-muted-foreground">px</span>
                        </div>
                        <p className="text-xs text-muted-foreground mt-2">
                            {TERMINAL_FONT_SIZE_MIN} – {TERMINAL_FONT_SIZE_MAX} px
                        </p>
                    </div>
                </div>
            </Card>
        </div>
    );
}
