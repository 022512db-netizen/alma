import { useState, useEffect } from 'react';
import { Card } from '@/components/ui/card';
import { Checkbox } from '@/components/ui/checkbox';
import { Input } from '@/components/ui/input';
import { Slider } from '@/components/ui/slider';
import { Button } from '@/components/ui/button';
import { Switch } from '@/components/ui/switch';
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover';
import { Command, CommandEmpty, CommandGroup, CommandInput, CommandItem, CommandList } from '@/components/ui/command';
import { AppSettings } from '@/types';
import { useI18n, useTheme } from '@/hooks';
import { LaptopMinimal, Moon, Sun, ChevronsUpDown, Check, List, LayoutGrid, Plus, Pencil, Trash2, FolderKanban } from 'lucide-react';
import { cn } from '@/lib/utils';
import useSWR from 'swr';
import { threadLabelsApiClient } from '@/services/threadLabelsApiClient';
import type { ThreadLabel } from '@/types/threadLabel';
import { LabelDialog } from '@/components/LabelDialog';
import { UI_FONT_SIZE_DEFAULT, UI_FONT_SIZE_MIN, UI_FONT_SIZE_MAX, clampUIFontSize } from '@/lib/ui-appearance-defaults';
import { isLayoutAtDefaults, resetLayoutUiSettings } from '@/lib/layoutReset';
import { usePlatformContext } from '@/contexts/usePlatformContext';
import { composeHapticSequence, fireHaptic, HAPTIC_DEFAULTS, HAPTIC_STYLES, HAPTIC_STRENGTHS } from '@/lib/haptics';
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

interface UISettingsProps {
    settings: AppSettings;
    onUpdate: (updates: Partial<AppSettings>) => void;
}

const TERMINAL_FONT_SIZE_MIN = 8;
const TERMINAL_FONT_SIZE_MAX = 24;
const DEFAULT_TERMINAL_FONT_SIZE = 13;
const DEFAULT_TERMINAL_FONT_FAMILY = 'Menlo, Monaco, "Courier New", monospace';
const DEFAULT_GLOBAL_FONT_FAMILY = '';

export function UISettings({ settings, onUpdate }: UISettingsProps) {
    const { t } = useI18n();
    const { theme, setTheme } = useTheme();
    const { isMac } = usePlatformContext();

    // Timeline rail haptics (macOS Force Touch). Every change fires a preview
    // sequence immediately so the user can FEEL the option they just picked.
    const hapticsValue = settings.ui.haptics ?? HAPTIC_DEFAULTS;
    const handleHapticsUpdate = (patch: Partial<NonNullable<AppSettings['ui']['haptics']>>) => {
        const next = { ...hapticsValue, ...patch };
        onUpdate({
            ui: {
                ...settings.ui,
                haptics: next,
            },
        });
        if (next.enabled) {
            fireHaptic(composeHapticSequence(next.style, next.strength));
        }
    };
    const [systemFonts, setSystemFonts] = useState<string[]>([]);
    const [fontComboOpen, setFontComboOpen] = useState(false);
    const [globalFontComboOpen, setGlobalFontComboOpen] = useState(false);
    const [isLoadingFonts, setIsLoadingFonts] = useState(false);

    // Label management state
    const [labelDialogOpen, setLabelDialogOpen] = useState(false);
    const [editingLabel, setEditingLabel] = useState<ThreadLabel | null>(null);
    const [deleteLabelConfirm, setDeleteLabelConfirm] = useState<ThreadLabel | null>(null);

    // Fetch labels when GTD mode is enabled
    const { data: labels = [], mutate: mutateLabels } = useSWR<ThreadLabel[]>(
        settings.ui.sidebarMode === 'gtd' ? 'thread-labels' : null,
        () => threadLabelsApiClient.getThreadLabels(),
        { revalidateOnFocus: false, dedupingInterval: 5000 }
    );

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

    const handleTerminalUpdate = (field: keyof AppSettings['terminal'], value: string | number | boolean) => {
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
        const clamped = clampUIFontSize(parsed);
        handleUIUpdate('fontSize', clamped);
    };

    const fontSizeValue = settings.ui.fontSize ?? UI_FONT_SIZE_DEFAULT;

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

    // Label management handlers
    const openLabelDialog = (label?: ThreadLabel) => {
        setEditingLabel(label ?? null);
        setLabelDialogOpen(true);
    };

    const handleSaveLabel = async (name: string, color: string) => {
        try {
            if (editingLabel) {
                await threadLabelsApiClient.updateThreadLabel(editingLabel.id, { name, color });
            } else {
                await threadLabelsApiClient.createThreadLabel({ name, color });
            }
            await mutateLabels();
            setLabelDialogOpen(false);
            setEditingLabel(null);
        } catch (error) {
            console.error('Failed to save label:', error);
        }
    };

    const handleDeleteLabel = async () => {
        if (!deleteLabelConfirm) return;

        try {
            await threadLabelsApiClient.deleteThreadLabel(deleteLabelConfirm.id);
            await mutateLabels();
            setDeleteLabelConfirm(null);
        } catch (error) {
            console.error('Failed to delete label:', error);
        }
    };

    return (
        <div className="space-y-6">
            {/* Appearance Settings */}
            <Card id="settings-ui-theme" className="p-6">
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
            <Card id="settings-ui-font" className="p-6">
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
                                min={UI_FONT_SIZE_MIN}
                                max={UI_FONT_SIZE_MAX}
                                step={1}
                                value={fontSizeValue}
                                onChange={event => handleFontSizeChange(event.target.value)}
                                className="w-24"
                            />
                            <span className="text-sm text-muted-foreground">px</span>
                        </div>
                        <p className="text-xs text-muted-foreground mt-2">
                            {UI_FONT_SIZE_MIN} – {UI_FONT_SIZE_MAX} px
                        </p>
                    </div>
                </div>
            </Card>

            {/* Layout Settings */}
            <Card id="settings-ui-layout" className="p-6">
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

                    {/* Layout reset: both divider widths back to stock in one settings write.
                        The main window's providers follow settings.ui, so this works from the
                        separate settings window too. */}
                    <div className="flex items-center justify-between gap-4">
                        <div>
                            <div className="text-sm font-medium">{t('layout.reset')}</div>
                            <p className="text-xs text-muted-foreground mt-0.5">{t('layout.resetDesc')}</p>
                        </div>
                        <Button
                            variant="outline"
                            size="sm"
                            className="shrink-0"
                            disabled={isLayoutAtDefaults(settings.ui)}
                            onClick={() => onUpdate({ ui: resetLayoutUiSettings(settings.ui) })}
                        >
                            {t('layout.resetAction')}
                        </Button>
                    </div>
                </div>
            </Card>

            {/* Sidebar Settings */}
            <Card id="settings-ui-sidebar" className="p-6">
                <h3 className="text-lg font-medium mb-4">{t('settings.ui.sidebarSettings')}</h3>
                <div className="space-y-4">
                    <div>
                        <label className="block text-sm font-medium mb-2">{t('settings.ui.sidebarMode')}</label>
                        <div className="grid grid-cols-3 gap-3">
                            {[
                                {
                                    value: 'project',
                                    label: t('settings.ui.sidebarProject'),
                                    icon: <FolderKanban size={20} />,
                                    desc: t('settings.ui.sidebarProjectDesc'),
                                },
                                { value: 'simple', label: t('settings.ui.sidebarSimple'), icon: <List size={20} />, desc: t('settings.ui.sidebarSimpleDesc') },
                                { value: 'gtd', label: t('settings.ui.sidebarGtd'), icon: <LayoutGrid size={20} />, desc: t('settings.ui.sidebarGtdDesc') },
                            ].map(mode => (
                                <button
                                    key={mode.value}
                                    onClick={() => handleUIUpdate('sidebarMode', mode.value)}
                                    className={`flex flex-col items-center justify-center p-4 gap-2 border rounded-lg text-center transition-all ${
                                        settings.ui.sidebarMode === mode.value
                                            ? 'border-primary bg-primary/10 text-primary dark:border-primary dark:bg-primary/20 dark:text-primary'
                                            : 'border-gray-200 hover:border-gray-300 dark:border-gray-700 dark:hover:border-gray-600'
                                    }`}
                                >
                                    {mode.icon}
                                    <div className="font-medium">{mode.label}</div>
                                    <div className="text-xs text-muted-foreground">{mode.desc}</div>
                                </button>
                            ))}
                        </div>
                    </div>

                    {/* Label Management - only shown in GTD mode */}
                    {settings.ui.sidebarMode === 'gtd' && (
                        <div className="pt-4 border-t">
                            <div className="flex items-center justify-between mb-3">
                                <label className="text-sm font-medium">{t('settings.ui.manageLabels')}</label>
                                <Button variant="outline" size="sm" onClick={() => openLabelDialog()} className="gap-1">
                                    <Plus size={14} />
                                    {t('settings.ui.addLabel')}
                                </Button>
                            </div>
                            <div className="space-y-2">
                                {labels.length === 0 ? (
                                    <p className="text-sm text-muted-foreground py-4 text-center">{t('settings.ui.noLabels')}</p>
                                ) : (
                                    labels.map(label => (
                                        <div
                                            key={label.id}
                                            className="flex items-center justify-between p-2 rounded-lg border bg-background hover:bg-muted/50 transition-colors"
                                        >
                                            <div className="flex items-center gap-2">
                                                <div className="w-4 h-4 rounded-full shrink-0" style={{ backgroundColor: label.color }} />
                                                <span className="text-sm font-medium">{label.name}</span>
                                            </div>
                                            <div className="flex items-center gap-1">
                                                <Button variant="ghost" size="icon" className="h-7 w-7" onClick={() => openLabelDialog(label)}>
                                                    <Pencil size={14} />
                                                </Button>
                                                <Button
                                                    variant="ghost"
                                                    size="icon"
                                                    className="h-7 w-7 text-destructive hover:text-destructive"
                                                    onClick={() => setDeleteLabelConfirm(label)}
                                                >
                                                    <Trash2 size={14} />
                                                </Button>
                                            </div>
                                        </div>
                                    ))
                                )}
                            </div>
                        </div>
                    )}
                </div>
            </Card>

            {/* Editor Settings */}
            <Card id="settings-ui-editor" className="p-6">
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

                    <label className="flex items-center gap-3">
                        <Checkbox
                            checked={settings.ui.showEditDiffPreview ?? true}
                            onCheckedChange={checked => handleUIUpdate('showEditDiffPreview', checked)}
                        />
                        <span className="text-sm font-medium">{t('settings.ui.showEditDiffPreview')}</span>
                    </label>
                    <p className="text-xs text-muted-foreground ml-7">{t('settings.ui.showEditDiffPreviewDesc')}</p>

                    <div className="pt-2">
                        <label className="block text-sm font-medium mb-2">{t('settings.ui.toolCardDefaultExpand')}</label>
                        <div className="grid grid-cols-3 gap-3">
                            {(
                                [
                                    { value: 'auto', label: t('settings.ui.toolCardExpandAuto'), desc: t('settings.ui.toolCardExpandAutoDesc') },
                                    { value: 'always', label: t('settings.ui.toolCardExpandAlways'), desc: t('settings.ui.toolCardExpandAlwaysDesc') },
                                    { value: 'never', label: t('settings.ui.toolCardExpandNever'), desc: t('settings.ui.toolCardExpandNeverDesc') },
                                ] as const
                            ).map(option => (
                                <button
                                    key={option.value}
                                    onClick={() => handleUIUpdate('toolCardDefaultExpand', option.value)}
                                    className={`p-3 border rounded-lg text-center transition-all ${
                                        (settings.ui.toolCardDefaultExpand ?? 'auto') === option.value
                                            ? 'border-primary bg-primary/10 text-primary dark:border-primary dark:bg-primary/20 dark:text-primary'
                                            : 'border-gray-200 hover:border-gray-300 dark:border-gray-700 dark:hover:border-gray-600'
                                    }`}
                                >
                                    <div className="font-medium">{option.label}</div>
                                    <div className="text-xs text-muted-foreground mt-1">{option.desc}</div>
                                </button>
                            ))}
                        </div>
                        <p className="text-xs text-muted-foreground mt-2">{t('settings.ui.toolCardDefaultExpandDesc')}</p>
                    </div>
                </div>
            </Card>

            {/* Timeline rail haptics (macOS Force Touch only) */}
            {isMac && (
                <Card id="settings-ui-haptics" className="p-6">
                    <h3 className="text-lg font-medium mb-1">{t('settings.ui.haptics')}</h3>
                    <p className="text-xs text-muted-foreground mb-4">{t('settings.ui.hapticsDesc')}</p>
                    <div className="space-y-4">
                        <div className="flex items-center justify-between">
                            <span className="text-sm font-medium">{t('settings.ui.hapticsEnabled')}</span>
                            <Switch checked={hapticsValue.enabled} onCheckedChange={checked => handleHapticsUpdate({ enabled: checked })} />
                        </div>
                        {hapticsValue.enabled && (
                            <>
                                <div>
                                    <label className="block text-sm font-medium mb-2">{t('settings.ui.hapticsStyle')}</label>
                                    <div className="grid grid-cols-3 gap-2">
                                        {HAPTIC_STYLES.map(style => (
                                            <button
                                                key={style}
                                                onClick={() => handleHapticsUpdate({ style })}
                                                className={`p-3 border rounded-lg text-center transition-all ${
                                                    hapticsValue.style === style
                                                        ? 'border-primary bg-primary/10 text-primary dark:border-primary dark:bg-primary/20 dark:text-primary'
                                                        : 'border-gray-200 hover:border-gray-300 dark:border-gray-700 dark:hover:border-gray-600'
                                                }`}
                                            >
                                                <div className="font-medium">{t(`settings.ui.hapticStyle_${style}`)}</div>
                                                <div className="text-xs text-muted-foreground mt-1">{t(`settings.ui.hapticStyle_${style}_desc`)}</div>
                                            </button>
                                        ))}
                                    </div>
                                </div>
                                <div>
                                    <label className="block text-sm font-medium mb-2">{t('settings.ui.hapticsStrength')}</label>
                                    <div className="grid grid-cols-3 gap-2">
                                        {HAPTIC_STRENGTHS.map(strength => (
                                            <button
                                                key={strength}
                                                onClick={() => handleHapticsUpdate({ strength })}
                                                className={`p-3 border rounded-lg text-center transition-all ${
                                                    hapticsValue.strength === strength
                                                        ? 'border-primary bg-primary/10 text-primary dark:border-primary dark:bg-primary/20 dark:text-primary'
                                                        : 'border-gray-200 hover:border-gray-300 dark:border-gray-700 dark:hover:border-gray-600'
                                                }`}
                                            >
                                                <div className="font-medium">{t(`settings.ui.hapticStrength_${strength}`)}</div>
                                            </button>
                                        ))}
                                    </div>
                                </div>
                                <p className="text-xs text-muted-foreground">{t('settings.ui.hapticsPreviewHint')}</p>
                            </>
                        )}
                    </div>
                </Card>
            )}

            {/* Terminal Settings */}
            <Card id="settings-ui-terminal" className="p-6">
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

                    <div className="flex items-center justify-between">
                        <div>
                            <label className="text-sm font-medium">{t('settings.ui.persistTerminals')}</label>
                            <p className="text-xs text-muted-foreground">{t('settings.ui.persistTerminalsDesc')}</p>
                        </div>
                        <Switch
                            checked={settings.terminal?.persistTerminals ?? true}
                            onCheckedChange={checked => handleTerminalUpdate('persistTerminals', checked)}
                        />
                    </div>

                    <div className="flex items-center justify-between">
                        <div>
                            <label className="text-sm font-medium">{t('settings.ui.terminalCursorBlink')}</label>
                            <p className="text-xs text-muted-foreground">{t('settings.ui.terminalCursorBlinkDesc')}</p>
                        </div>
                        <Switch checked={settings.terminal?.cursorBlink ?? true} onCheckedChange={checked => handleTerminalUpdate('cursorBlink', checked)} />
                    </div>
                </div>
            </Card>

            {/* Label Dialog */}
            <LabelDialog
                open={labelDialogOpen}
                onOpenChange={open => {
                    setLabelDialogOpen(open);
                    if (!open) setEditingLabel(null);
                }}
                label={editingLabel}
                onSave={handleSaveLabel}
            />

            {/* Delete Label Confirmation */}
            <AlertDialog open={!!deleteLabelConfirm} onOpenChange={() => setDeleteLabelConfirm(null)}>
                <AlertDialogContent>
                    <AlertDialogHeader>
                        <AlertDialogTitle>{t('settings.ui.deleteLabelTitle')}</AlertDialogTitle>
                        <AlertDialogDescription>{t('settings.ui.deleteLabelDesc')}</AlertDialogDescription>
                    </AlertDialogHeader>
                    <AlertDialogFooter>
                        <AlertDialogCancel>{t('common.cancel')}</AlertDialogCancel>
                        <AlertDialogAction
                            className="border border-destructive bg-transparent text-destructive hover:bg-destructive hover:text-white"
                            onClick={handleDeleteLabel}
                        >
                            {t('common.delete')}
                        </AlertDialogAction>
                    </AlertDialogFooter>
                </AlertDialogContent>
            </AlertDialog>
        </div>
    );
}
