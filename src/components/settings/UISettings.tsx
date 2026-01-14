import { useState, useEffect } from 'react';
import { Card } from '@/components/ui/card';
import { Checkbox } from '@/components/ui/checkbox';
import { Input } from '@/components/ui/input';
import { Slider } from '@/components/ui/slider';
import { Button } from '@/components/ui/button';
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover';
import { Command, CommandEmpty, CommandGroup, CommandInput, CommandItem, CommandList } from '@/components/ui/command';
import { AppSettings } from '@/types';
import { useI18n, useTheme } from '@/hooks';
import { LaptopMinimal, Moon, Sun, ChevronsUpDown, Check } from 'lucide-react';
import { cn } from '@/lib/utils';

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
const DEFAULT_GLOBAL_FONT_FAMILY = '';

export function UISettings({ settings, onUpdate }: UISettingsProps) {
    const { t } = useI18n();
    const { theme, setTheme } = useTheme();
    const [systemFonts, setSystemFonts] = useState<string[]>([]);
    const [fontComboOpen, setFontComboOpen] = useState(false);
    const [globalFontComboOpen, setGlobalFontComboOpen] = useState(false);
    const [isLoadingFonts, setIsLoadingFonts] = useState(false);

    // Fetch system fonts on mount
    useEffect(() => {
        const fetchFonts = async () => {
            setIsLoadingFonts(true);
            try {
                const info = await window.apiServer?.getInfo();
                if (!info?.baseURL) {
                    console.error('API server not available');
                    return;
                }
                const response = await fetch(`${info.baseURL}/api/system/fonts`);
                if (response.ok) {
                    const data = await response.json();
                    setSystemFonts(data.fonts || []);
                }
            } catch (error) {
                console.error('Failed to fetch system fonts:', error);
            } finally {
                setIsLoadingFonts(false);
            }
        };
        fetchFonts();
    }, []);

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

    const globalFontFamily = settings.ui?.fontFamily ?? DEFAULT_GLOBAL_FONT_FAMILY;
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
                        <label className="block text-sm font-medium mb-2">{t('settings.ui.fontFamily')}</label>
                        <Popover open={globalFontComboOpen} onOpenChange={setGlobalFontComboOpen}>
                            <PopoverTrigger asChild>
                                <Button
                                    variant="outline"
                                    role="combobox"
                                    aria-expanded={globalFontComboOpen}
                                    className="w-full justify-between font-normal"
                                    disabled={isLoadingFonts}
                                >
                                    <span style={{ fontFamily: globalFontFamily || undefined }} className="truncate">
                                        {globalFontFamily || t('settings.ui.systemDefault')}
                                    </span>
                                    <ChevronsUpDown className="ml-2 h-4 w-4 shrink-0 opacity-50" />
                                </Button>
                            </PopoverTrigger>
                            <PopoverContent className="w-[--radix-popover-trigger-width] p-0" align="start">
                                <Command>
                                    <CommandInput placeholder={t('settings.ui.searchFonts')} />
                                    <CommandList>
                                        <CommandEmpty>{t('settings.ui.noFontsFound')}</CommandEmpty>
                                        <CommandGroup>
                                            <CommandItem
                                                value=""
                                                onSelect={() => {
                                                    handleUIUpdate('fontFamily', '');
                                                    setGlobalFontComboOpen(false);
                                                }}
                                            >
                                                <Check className={cn('mr-2 h-4 w-4', !globalFontFamily ? 'opacity-100' : 'opacity-0')} />
                                                <span>{t('settings.ui.systemDefault')}</span>
                                            </CommandItem>
                                            {systemFonts.map(font => (
                                                <CommandItem
                                                    key={font}
                                                    value={font}
                                                    onSelect={() => {
                                                        handleUIUpdate('fontFamily', font);
                                                        setGlobalFontComboOpen(false);
                                                    }}
                                                >
                                                    <Check className={cn('mr-2 h-4 w-4', globalFontFamily === font ? 'opacity-100' : 'opacity-0')} />
                                                    <span style={{ fontFamily: font }}>{font}</span>
                                                </CommandItem>
                                            ))}
                                        </CommandGroup>
                                    </CommandList>
                                </Command>
                            </PopoverContent>
                        </Popover>
                        <p className="text-xs text-muted-foreground mt-2">{t('settings.ui.fontFamilyDesc')}</p>
                    </div>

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

                    <label className="flex items-center gap-3">
                        <Checkbox checked={settings.ui.useSystemCaret} onCheckedChange={checked => handleUIUpdate('useSystemCaret', checked)} />
                        <span className="text-sm font-medium">{t('settings.ui.useSystemCaret')}</span>
                    </label>
                    <p className="text-xs text-muted-foreground ml-7">{t('settings.ui.useSystemCaretDesc')}</p>
                </div>
            </Card>

            {/* Terminal Settings */}
            <Card className="p-6">
                <h3 className="text-lg font-medium mb-4">{t('settings.ui.terminalSettings')}</h3>
                <div className="space-y-4">
                    <div>
                        <label className="block text-sm font-medium mb-2">{t('settings.ui.terminalFontFamily')}</label>
                        <Popover open={fontComboOpen} onOpenChange={setFontComboOpen}>
                            <PopoverTrigger asChild>
                                <Button
                                    variant="outline"
                                    role="combobox"
                                    aria-expanded={fontComboOpen}
                                    className="w-full justify-between font-normal"
                                    disabled={isLoadingFonts}
                                >
                                    <span style={{ fontFamily: terminalFontFamily }} className="truncate">
                                        {terminalFontFamily || t('settings.ui.selectFont')}
                                    </span>
                                    <ChevronsUpDown className="ml-2 h-4 w-4 shrink-0 opacity-50" />
                                </Button>
                            </PopoverTrigger>
                            <PopoverContent className="w-[--radix-popover-trigger-width] p-0" align="start">
                                <Command>
                                    <CommandInput placeholder={t('settings.ui.searchFonts')} />
                                    <CommandList>
                                        <CommandEmpty>{t('settings.ui.noFontsFound')}</CommandEmpty>
                                        <CommandGroup>
                                            {systemFonts.map(font => (
                                                <CommandItem
                                                    key={font}
                                                    value={font}
                                                    onSelect={() => {
                                                        handleTerminalUpdate('fontFamily', font);
                                                        setFontComboOpen(false);
                                                    }}
                                                >
                                                    <Check className={cn('mr-2 h-4 w-4', terminalFontFamily === font ? 'opacity-100' : 'opacity-0')} />
                                                    <span style={{ fontFamily: font }}>{font}</span>
                                                </CommandItem>
                                            ))}
                                        </CommandGroup>
                                    </CommandList>
                                </Command>
                            </PopoverContent>
                        </Popover>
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
