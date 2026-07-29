import { useState, useMemo, useCallback } from 'react';
import { Card } from '@/components/ui/card';
import { Input } from '@/components/ui/input';
import { Button } from '@/components/ui/button';
import { Switch } from '@/components/ui/switch';
import { AppSettings } from '@/types';
import { useI18n } from '@/hooks';
import { useTheme } from '@/hooks/useTheme';
import { useCustomThemes } from '@/hooks/useCustomThemes';
import { usePluginThemes, type PluginThemeInfo } from '@/hooks/usePluginThemes';
import { getDarkThemes, getLightThemes, type ThemeInfo, createCustomThemeName, isCustomTheme, applyBase46Theme } from '@/themes/theme-utils';
import { settingsSyncClient } from '@/lib/settingsSync';
import { Check, Search, Moon, Sun, Plus, Pencil, Trash2, Palette, Plug } from 'lucide-react';
import { cn } from '@/lib/utils';
import { ThemeEditorDialog } from './ThemeEditorDialog';
import { ThemePreviewCompact } from './ThemePreview';
import type { CustomTheme, CreateCustomThemeInput } from '@/services/customThemesApiClient';
import { toast } from 'sonner';
import {
    AlertDialog,
    AlertDialogAction,
    AlertDialogCancel,
    AlertDialogContent,
    AlertDialogDescription,
    AlertDialogFooter,
    AlertDialogHeader,
    AlertDialogTitle,
} from '@/components/ui/alert-dialog';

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
    customThemeSelected?: boolean; // true when a custom theme is selected
}

function ThemeSection({ title, icon, themes, selectedTheme, onSelectTheme, searchQuery, customThemeSelected }: ThemeSectionProps) {
    const { t } = useI18n();

    const filteredThemes = useMemo(() => {
        if (!searchQuery) return themes;
        const query = searchQuery.toLowerCase();
        return themes.filter(theme => theme.name.toLowerCase().includes(query) || theme.displayName.toLowerCase().includes(query));
    }, [themes, searchQuery]);

    // Default is selected only when selectedTheme is null AND no custom theme is selected
    const isDefaultSelected = selectedTheme === null && !customThemeSelected;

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
                        isDefaultSelected ? 'border-primary bg-primary/10 ring-1 ring-primary' : 'border-border hover:bg-muted/50'
                    )}
                >
                    <div className="flex gap-1 mb-2">
                        <div className="w-4 h-4 rounded-sm border border-dashed border-muted-foreground/50" />
                        <div className="w-4 h-4 rounded-sm border border-dashed border-muted-foreground/50" />
                        <div className="w-4 h-4 rounded-sm border border-dashed border-muted-foreground/50" />
                    </div>
                    <div className="text-sm font-medium">{t('settings.themeConfig.default')}</div>
                    {isDefaultSelected && (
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
    const { effectiveTheme } = useTheme();
    const [searchQuery, setSearchQuery] = useState('');
    const [editorOpen, setEditorOpen] = useState(false);
    const [editingTheme, setEditingTheme] = useState<CustomTheme | null>(null);
    const [deleteDialogOpen, setDeleteDialogOpen] = useState(false);
    const [themeToDelete, setThemeToDelete] = useState<CustomTheme | null>(null);

    const { themes: customThemes, createTheme, updateTheme, deleteTheme } = useCustomThemes();
    const {
        darkThemes: pluginDarkThemes,
        lightThemes: pluginLightThemes,
        currentThemeId: pluginThemeId,
        applyTheme: applyPluginTheme,
        clearTheme: clearPluginTheme,
    } = usePluginThemes();

    const darkThemes = useMemo(() => getDarkThemes(), []);
    const lightThemes = useMemo(() => getLightThemes(), []);

    // Filter custom themes by type
    const customDarkThemes = useMemo(() => customThemes.filter(t => t.type === 'dark'), [customThemes]);
    const customLightThemes = useMemo(() => customThemes.filter(t => t.type === 'light'), [customThemes]);

    const handleThemeConfigUpdate = useCallback(
        (updates: Partial<AppSettings['themeConfig']>) => {
            // Update settings state
            onUpdate({
                themeConfig: {
                    ...settings.themeConfig,
                    ...updates,
                },
            });

            // Immediately preview the theme if it matches the current mode
            if ('darkTheme' in updates && effectiveTheme === 'dark') {
                const themeName = updates.darkTheme ?? null;
                applyBase46Theme(themeName);
                // Broadcast theme preview to other windows
                settingsSyncClient.sendThemePreview(themeName);
            } else if ('lightTheme' in updates && effectiveTheme === 'light') {
                const themeName = updates.lightTheme ?? null;
                applyBase46Theme(themeName);
                // Broadcast theme preview to other windows
                settingsSyncClient.sendThemePreview(themeName);
            }
        },
        [onUpdate, settings.themeConfig, effectiveTheme]
    );

    const currentDarkTheme = settings.themeConfig?.darkTheme ?? null;
    const currentLightTheme = settings.themeConfig?.lightTheme ?? null;

    // Create new theme
    const handleCreateTheme = useCallback(() => {
        setEditingTheme(null);
        setEditorOpen(true);
    }, []);

    // Edit existing theme
    const handleEditTheme = useCallback((theme: CustomTheme) => {
        setEditingTheme(theme);
        setEditorOpen(true);
    }, []);

    // Save theme (create or update)
    const handleSaveTheme = useCallback(
        async (data: CreateCustomThemeInput) => {
            if (editingTheme) {
                await updateTheme(editingTheme.id, data);
                toast.success(t('settings.themeEditor.updateSuccess'));
            } else {
                await createTheme(data);
                toast.success(t('settings.themeEditor.createSuccess'));
            }
        },
        [editingTheme, createTheme, updateTheme, t]
    );

    // Confirm delete theme
    const handleConfirmDelete = useCallback((theme: CustomTheme) => {
        setThemeToDelete(theme);
        setDeleteDialogOpen(true);
    }, []);

    // Execute delete theme
    const handleDeleteTheme = useCallback(async () => {
        if (!themeToDelete) return;

        // Check if theme is currently selected
        const themePrefixedName = createCustomThemeName(themeToDelete.name);
        if (currentDarkTheme === themePrefixedName) {
            handleThemeConfigUpdate({ darkTheme: null });
        }
        if (currentLightTheme === themePrefixedName) {
            handleThemeConfigUpdate({ lightTheme: null });
        }

        await deleteTheme(themeToDelete.id);
        toast.success(t('settings.themeEditor.deleteSuccess'));
        setDeleteDialogOpen(false);
        setThemeToDelete(null);
    }, [themeToDelete, currentDarkTheme, currentLightTheme, deleteTheme, t, handleThemeConfigUpdate]);

    // Select custom theme
    const handleSelectCustomTheme = useCallback(
        (theme: CustomTheme, mode: 'dark' | 'light') => {
            const prefixedName = createCustomThemeName(theme.name);
            if (mode === 'dark') {
                handleThemeConfigUpdate({ darkTheme: prefixedName });
            } else {
                handleThemeConfigUpdate({ lightTheme: prefixedName });
            }
        },
        [handleThemeConfigUpdate]
    );

    // Select plugin theme
    const handleSelectPluginTheme = useCallback(
        async (theme: PluginThemeInfo) => {
            try {
                await applyPluginTheme(theme.id);
                // Also update settings to persist the selection
                handleThemeConfigUpdate({ pluginThemeId: theme.id });
            } catch (error) {
                console.error('Failed to apply plugin theme:', error);
            }
        },
        [applyPluginTheme, handleThemeConfigUpdate]
    );

    // Clear plugin theme
    const handleClearPluginTheme = useCallback(async () => {
        try {
            await clearPluginTheme();
            // Also update settings to clear the persisted selection
            handleThemeConfigUpdate({ pluginThemeId: null });
        } catch (error) {
            console.error('Failed to clear plugin theme:', error);
        }
    }, [clearPluginTheme, handleThemeConfigUpdate]);

    const win98Selected = currentDarkTheme === 'win98' || currentLightTheme === 'win98';
    const win98TrailEnabled = settings.themeConfig?.win98Trail !== false;
    const win98PixelFontEnabled = settings.themeConfig?.win98PixelFont !== false;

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

            {/* Win98 easter egg switch — only meaningful while win98 is selected */}
            {win98Selected && (
                <Card className="p-6">
                    <div className="space-y-4">
                        <div className="flex items-center justify-between gap-4">
                            <div>
                                <h3 className="text-sm font-medium">{t('settings.themeConfig.win98Trail')}</h3>
                                <p className="text-sm text-muted-foreground mt-1">{t('settings.themeConfig.win98TrailDesc')}</p>
                            </div>
                            <Switch checked={win98TrailEnabled} onCheckedChange={checked => handleThemeConfigUpdate({ win98Trail: checked })} />
                        </div>
                        <div className="flex items-center justify-between gap-4">
                            <div>
                                <h3 className="text-sm font-medium">{t('settings.themeConfig.win98PixelFont')}</h3>
                                <p className="text-sm text-muted-foreground mt-1">{t('settings.themeConfig.win98PixelFontDesc')}</p>
                            </div>
                            <Switch checked={win98PixelFontEnabled} onCheckedChange={checked => handleThemeConfigUpdate({ win98PixelFont: checked })} />
                        </div>
                    </div>
                </Card>
            )}

            {/* Custom Themes */}
            <Card className="p-6">
                <div className="flex items-center justify-between mb-4">
                    <div>
                        <h3 className="text-lg font-medium flex items-center gap-2">
                            <Palette className="w-5 h-5" />
                            {t('settings.themeConfig.customThemes')}
                        </h3>
                        <p className="text-sm text-muted-foreground mt-1">{t('settings.themeConfig.customThemesDesc')}</p>
                    </div>
                    <Button onClick={handleCreateTheme} size="sm">
                        <Plus className="w-4 h-4 mr-1" />
                        {t('settings.themeConfig.createTheme')}
                    </Button>
                </div>

                {customThemes.length === 0 ? (
                    <div className="text-center py-8 text-muted-foreground border border-dashed rounded-lg">{t('settings.themeConfig.noCustomThemes')}</div>
                ) : (
                    <div className="space-y-4">
                        {/* Custom Dark Themes */}
                        {customDarkThemes.length > 0 && (
                            <div>
                                <div className="flex items-center gap-2 mb-2">
                                    <Moon className="w-4 h-4" />
                                    <span className="text-sm font-medium">{t('settings.themeConfig.customDarkThemes')}</span>
                                </div>
                                <div className="grid grid-cols-2 sm:grid-cols-3 gap-3">
                                    {customDarkThemes.map(theme => (
                                        <CustomThemeCard
                                            key={theme.id}
                                            theme={theme}
                                            isSelected={currentDarkTheme === createCustomThemeName(theme.name)}
                                            onSelect={() => handleSelectCustomTheme(theme, 'dark')}
                                            onEdit={() => handleEditTheme(theme)}
                                            onDelete={() => handleConfirmDelete(theme)}
                                        />
                                    ))}
                                </div>
                            </div>
                        )}

                        {/* Custom Light Themes */}
                        {customLightThemes.length > 0 && (
                            <div>
                                <div className="flex items-center gap-2 mb-2">
                                    <Sun className="w-4 h-4" />
                                    <span className="text-sm font-medium">{t('settings.themeConfig.customLightThemes')}</span>
                                </div>
                                <div className="grid grid-cols-2 sm:grid-cols-3 gap-3">
                                    {customLightThemes.map(theme => (
                                        <CustomThemeCard
                                            key={theme.id}
                                            theme={theme}
                                            isSelected={currentLightTheme === createCustomThemeName(theme.name)}
                                            onSelect={() => handleSelectCustomTheme(theme, 'light')}
                                            onEdit={() => handleEditTheme(theme)}
                                            onDelete={() => handleConfirmDelete(theme)}
                                        />
                                    ))}
                                </div>
                            </div>
                        )}
                    </div>
                )}
            </Card>

            {/* Plugin Themes */}
            {(pluginDarkThemes.length > 0 || pluginLightThemes.length > 0) && (
                <Card className="p-6">
                    <div className="flex items-center justify-between mb-4">
                        <div>
                            <h3 className="text-lg font-medium flex items-center gap-2">
                                <Plug className="w-5 h-5" />
                                {t('settings.themeConfig.pluginThemes')}
                            </h3>
                            <p className="text-sm text-muted-foreground mt-1">{t('settings.themeConfig.pluginThemesDesc')}</p>
                        </div>
                        {pluginThemeId && (
                            <Button variant="outline" size="sm" onClick={handleClearPluginTheme}>
                                {t('settings.themeConfig.clearPluginTheme')}
                            </Button>
                        )}
                    </div>

                    <div className="space-y-4">
                        {/* Plugin Dark Themes */}
                        {pluginDarkThemes.length > 0 && (
                            <div>
                                <div className="flex items-center gap-2 mb-2">
                                    <Moon className="w-4 h-4" />
                                    <span className="text-sm font-medium">{t('settings.themeConfig.pluginDarkThemes')}</span>
                                </div>
                                <div className="grid grid-cols-2 sm:grid-cols-3 md:grid-cols-4 gap-3">
                                    {pluginDarkThemes.map(theme => (
                                        <PluginThemeCard
                                            key={theme.id}
                                            theme={theme}
                                            isSelected={pluginThemeId === theme.id}
                                            onSelect={() => handleSelectPluginTheme(theme)}
                                        />
                                    ))}
                                </div>
                            </div>
                        )}

                        {/* Plugin Light Themes */}
                        {pluginLightThemes.length > 0 && (
                            <div>
                                <div className="flex items-center gap-2 mb-2">
                                    <Sun className="w-4 h-4" />
                                    <span className="text-sm font-medium">{t('settings.themeConfig.pluginLightThemes')}</span>
                                </div>
                                <div className="grid grid-cols-2 sm:grid-cols-3 md:grid-cols-4 gap-3">
                                    {pluginLightThemes.map(theme => (
                                        <PluginThemeCard
                                            key={theme.id}
                                            theme={theme}
                                            isSelected={pluginThemeId === theme.id}
                                            onSelect={() => handleSelectPluginTheme(theme)}
                                        />
                                    ))}
                                </div>
                            </div>
                        )}
                    </div>
                </Card>
            )}

            {/* Dark Mode Themes */}
            <Card className="p-6">
                <h3 className="text-lg font-medium mb-4">{t('settings.themeConfig.darkModeTheme')}</h3>
                <p className="text-sm text-muted-foreground mb-4">{t('settings.themeConfig.darkModeThemeDesc')}</p>
                <ThemeSection
                    title={t('settings.themeConfig.darkThemes')}
                    icon={<Moon className="w-4 h-4" />}
                    themes={darkThemes}
                    selectedTheme={pluginThemeId || isCustomTheme(currentDarkTheme) ? null : currentDarkTheme}
                    onSelectTheme={async name => {
                        if (pluginThemeId) {
                            await clearPluginTheme();
                            // Update both pluginThemeId and darkTheme in one call to avoid state override
                            handleThemeConfigUpdate({ pluginThemeId: null, darkTheme: name });
                        } else {
                            handleThemeConfigUpdate({ darkTheme: name });
                        }
                    }}
                    searchQuery={searchQuery}
                    customThemeSelected={isCustomTheme(currentDarkTheme) || !!pluginThemeId}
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
                    selectedTheme={pluginThemeId || isCustomTheme(currentLightTheme) ? null : currentLightTheme}
                    onSelectTheme={async name => {
                        if (pluginThemeId) {
                            await clearPluginTheme();
                            // Update both pluginThemeId and lightTheme in one call to avoid state override
                            handleThemeConfigUpdate({ pluginThemeId: null, lightTheme: name });
                        } else {
                            handleThemeConfigUpdate({ lightTheme: name });
                        }
                    }}
                    searchQuery={searchQuery}
                    customThemeSelected={isCustomTheme(currentLightTheme) || !!pluginThemeId}
                />
            </Card>

            {/* Theme count info */}
            <div className="text-center text-sm text-muted-foreground">
                {t('settings.themeConfig.themeCount', {
                    dark: darkThemes.length,
                    light: lightThemes.length,
                    custom: customThemes.length,
                })}
            </div>

            {/* Theme Editor Dialog */}
            <ThemeEditorDialog
                open={editorOpen}
                onOpenChange={setEditorOpen}
                theme={editingTheme}
                onSave={handleSaveTheme}
                mode={editingTheme ? 'edit' : 'create'}
            />

            {/* Delete Confirmation Dialog */}
            <AlertDialog open={deleteDialogOpen} onOpenChange={setDeleteDialogOpen}>
                <AlertDialogContent>
                    <AlertDialogHeader>
                        <AlertDialogTitle>{t('settings.themeEditor.deleteTitle')}</AlertDialogTitle>
                        <AlertDialogDescription>{t('settings.themeEditor.deleteDescription', { name: themeToDelete?.displayName })}</AlertDialogDescription>
                    </AlertDialogHeader>
                    <AlertDialogFooter>
                        <AlertDialogCancel>{t('common.cancel')}</AlertDialogCancel>
                        <AlertDialogAction
                            onClick={handleDeleteTheme}
                            className="border border-destructive bg-transparent text-destructive hover:bg-destructive hover:text-white"
                        >
                            {t('common.delete')}
                        </AlertDialogAction>
                    </AlertDialogFooter>
                </AlertDialogContent>
            </AlertDialog>
        </div>
    );
}

// Custom theme card component
interface CustomThemeCardProps {
    theme: CustomTheme;
    isSelected: boolean;
    onSelect: () => void;
    onEdit: () => void;
    onDelete: () => void;
}

function CustomThemeCard({ theme, isSelected, onSelect, onEdit, onDelete }: CustomThemeCardProps) {
    return (
        <button
            onClick={onSelect}
            className={cn(
                'relative flex flex-col p-3 border rounded-lg transition-all text-left',
                'hover:border-primary/50',
                isSelected ? 'border-primary bg-primary/10 ring-1 ring-primary' : 'border-border hover:bg-muted/50'
            )}
        >
            {/* Color preview */}
            <ThemePreviewCompact type={theme.type} base30={theme.base30} className="mb-2" />
            <div className="text-sm font-medium truncate">{theme.displayName}</div>
            {theme.basedOn && <div className="text-xs text-muted-foreground truncate">Based on: {theme.basedOn}</div>}

            {/* Action buttons */}
            <div className="flex gap-1 mt-2">
                <Button
                    variant="ghost"
                    size="sm"
                    className="h-7 px-2"
                    onClick={e => {
                        e.stopPropagation();
                        onEdit();
                    }}
                >
                    <Pencil className="w-3 h-3" />
                </Button>
                <Button
                    variant="ghost"
                    size="sm"
                    className="h-7 px-2 text-destructive hover:text-destructive"
                    onClick={e => {
                        e.stopPropagation();
                        onDelete();
                    }}
                >
                    <Trash2 className="w-3 h-3" />
                </Button>
            </div>

            {/* Selected indicator */}
            {isSelected && (
                <div className="absolute top-2 right-2 w-5 h-5 bg-primary rounded-full flex items-center justify-center">
                    <Check className="w-3 h-3 text-primary-foreground" />
                </div>
            )}
        </button>
    );
}

// Plugin theme card component
interface PluginThemeCardProps {
    theme: PluginThemeInfo;
    isSelected: boolean;
    onSelect: () => void;
}

function PluginThemeCard({ theme, isSelected, onSelect }: PluginThemeCardProps) {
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
            {/* Plugin badge */}
            <div className="absolute top-2 left-2 flex items-center gap-1 px-1.5 py-0.5 bg-muted/80 rounded text-[10px] text-muted-foreground">
                <Plug className="w-2.5 h-2.5" />
                <span>Plugin</span>
            </div>

            {/* Color preview swatches */}
            <div className="flex gap-1 mb-2 mt-5">
                {colors.slice(0, 6).map((color: string, idx: number) => (
                    <div key={idx} className="w-4 h-4 rounded-sm border border-black/10" style={{ backgroundColor: color }} />
                ))}
            </div>

            {/* Theme name */}
            <div className="text-sm font-medium truncate">{theme.displayName}</div>
            {theme.author && <div className="text-xs text-muted-foreground truncate">by {theme.author}</div>}

            {/* Selected indicator */}
            {isSelected && (
                <div className="absolute top-2 right-2 w-5 h-5 bg-primary rounded-full flex items-center justify-center">
                    <Check className="w-3 h-3 text-primary-foreground" />
                </div>
            )}
        </button>
    );
}
