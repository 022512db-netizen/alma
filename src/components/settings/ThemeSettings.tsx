import { useState, useMemo } from 'react';
import { Card } from '@/components/ui/card';
import { Input } from '@/components/ui/input';
import { AppSettings } from '@/types';
import { useI18n } from '@/hooks';
import { getDarkThemes, getLightThemes, type ThemeInfo } from '@/themes/theme-utils';
import { Check, Search, Moon, Sun } from 'lucide-react';
import { cn } from '@/lib/utils';

interface ThemeSettingsProps {
    settings: AppSettings;
    onUpdate: (updates: Partial<AppSettings>) => void;
}

interface ThemeCardProps {
    theme: ThemeInfo;
    isSelected: boolean;
    onSelect: () => void;
}

function ThemeCard({ theme, isSelected, onSelect }: ThemeCardProps) {
    const colors = theme.previewColors;

    return (
        <button
            onClick={onSelect}
            className={cn(
                'relative flex flex-col p-3 border rounded-lg transition-all text-left',
                'hover:border-primary/50',
                isSelected ? 'border-primary bg-primary/10 ring-1 ring-primary' : 'border-border hover:bg-muted/50'
            )}
        >
            {/* Color preview swatches */}
            <div className="flex gap-1 mb-2">
                {colors.slice(0, 6).map((color: string, idx: number) => (
                    <div key={idx} className="w-4 h-4 rounded-sm border border-black/10" style={{ backgroundColor: color }} />
                ))}
            </div>

            {/* Theme name */}
            <div className="text-sm font-medium truncate">{theme.displayName}</div>

            {/* Selected indicator */}
            {isSelected && (
                <div className="absolute top-2 right-2 w-5 h-5 bg-primary rounded-full flex items-center justify-center">
                    <Check className="w-3 h-3 text-primary-foreground" />
                </div>
            )}
        </button>
    );
}

interface ThemeSectionProps {
    title: string;
    icon: React.ReactNode;
    themes: ThemeInfo[];
    selectedTheme: string | null;
    onSelectTheme: (themeName: string | null) => void;
    searchQuery: string;
}

function ThemeSection({ title, icon, themes, selectedTheme, onSelectTheme, searchQuery }: ThemeSectionProps) {
    const { t } = useI18n();

    const filteredThemes = useMemo(() => {
        if (!searchQuery) return themes;
        const query = searchQuery.toLowerCase();
        return themes.filter(theme => theme.name.toLowerCase().includes(query) || theme.displayName.toLowerCase().includes(query));
    }, [themes, searchQuery]);

    return (
        <div>
            <div className="flex items-center gap-2 mb-3">
                {icon}
                <h4 className="text-sm font-medium">{title}</h4>
            </div>

            <div className="grid grid-cols-2 sm:grid-cols-3 md:grid-cols-4 gap-3">
                {/* Default option */}
                <button
                    onClick={() => onSelectTheme(null)}
                    className={cn(
                        'relative flex flex-col p-3 border rounded-lg transition-all text-left',
                        'hover:border-primary/50',
                        selectedTheme === null ? 'border-primary bg-primary/10 ring-1 ring-primary' : 'border-border hover:bg-muted/50'
                    )}
                >
                    <div className="flex gap-1 mb-2">
                        <div className="w-4 h-4 rounded-sm border border-dashed border-muted-foreground/50" />
                        <div className="w-4 h-4 rounded-sm border border-dashed border-muted-foreground/50" />
                        <div className="w-4 h-4 rounded-sm border border-dashed border-muted-foreground/50" />
                    </div>
                    <div className="text-sm font-medium">{t('settings.themeConfig.default')}</div>
                    {selectedTheme === null && (
                        <div className="absolute top-2 right-2 w-5 h-5 bg-primary rounded-full flex items-center justify-center">
                            <Check className="w-3 h-3 text-primary-foreground" />
                        </div>
                    )}
                </button>

                {/* Theme cards */}
                {filteredThemes.map(theme => (
                    <ThemeCard key={theme.name} theme={theme} isSelected={selectedTheme === theme.name} onSelect={() => onSelectTheme(theme.name)} />
                ))}
            </div>

            {filteredThemes.length === 0 && searchQuery && (
                <div className="text-center py-8 text-muted-foreground">{t('settings.themeConfig.noThemesFound')}</div>
            )}
        </div>
    );
}

export function ThemeSettings({ settings, onUpdate }: ThemeSettingsProps) {
    const { t } = useI18n();
    const [searchQuery, setSearchQuery] = useState('');

    const darkThemes = useMemo(() => getDarkThemes(), []);
    const lightThemes = useMemo(() => getLightThemes(), []);

    const handleThemeConfigUpdate = (field: keyof AppSettings['themeConfig'], value: string | null | AppSettings['themeConfig']['nvchad']) => {
        onUpdate({
            themeConfig: {
                ...settings.themeConfig,
                [field]: value,
            },
        });
    };

    const currentDarkTheme = settings.themeConfig?.darkTheme ?? null;
    const currentLightTheme = settings.themeConfig?.lightTheme ?? null;

    return (
        <div className="space-y-6">
            {/* Search */}
            <div className="relative">
                <Search className="absolute left-3 top-1/2 -translate-y-1/2 w-4 h-4 text-muted-foreground" />
                <Input
                    placeholder={t('settings.themeConfig.searchPlaceholder')}
                    value={searchQuery}
                    onChange={e => setSearchQuery(e.target.value)}
                    className="pl-9"
                />
            </div>

            {/* Dark Mode Themes */}
            <Card className="p-6">
                <h3 className="text-lg font-medium mb-4">{t('settings.themeConfig.darkModeTheme')}</h3>
                <p className="text-sm text-muted-foreground mb-4">{t('settings.themeConfig.darkModeThemeDesc')}</p>
                <ThemeSection
                    title={t('settings.themeConfig.darkThemes')}
                    icon={<Moon className="w-4 h-4" />}
                    themes={darkThemes}
                    selectedTheme={currentDarkTheme}
                    onSelectTheme={name => handleThemeConfigUpdate('darkTheme', name)}
                    searchQuery={searchQuery}
                />
            </Card>

            {/* Light Mode Themes */}
            <Card className="p-6">
                <h3 className="text-lg font-medium mb-4">{t('settings.themeConfig.lightModeTheme')}</h3>
                <p className="text-sm text-muted-foreground mb-4">{t('settings.themeConfig.lightModeThemeDesc')}</p>
                <ThemeSection
                    title={t('settings.themeConfig.lightThemes')}
                    icon={<Sun className="w-4 h-4" />}
                    themes={lightThemes}
                    selectedTheme={currentLightTheme}
                    onSelectTheme={name => handleThemeConfigUpdate('lightTheme', name)}
                    searchQuery={searchQuery}
                />
            </Card>

            {/* Theme count info */}
            <div className="text-center text-sm text-muted-foreground">
                {t('settings.themeConfig.themeCount', {
                    dark: darkThemes.length,
                    light: lightThemes.length,
                })}
            </div>
        </div>
    );
}
