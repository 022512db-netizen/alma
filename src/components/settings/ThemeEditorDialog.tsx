import { useState, useCallback, useMemo, useEffect } from 'react';
import { useTranslation } from 'react-i18next';
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import { Label } from '@/components/ui/label';
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select';
import { OverflowContainer } from '@/components/ui/overflow-container';
import { Textarea } from '@/components/ui/textarea';
import { toast } from 'sonner';
import { Copy, Upload, Palette, Code, Sparkles, Settings2 } from 'lucide-react';
import { ColorGroup } from './ColorGroup';
import { BASE30_GROUPS, BASE16_GROUPS } from './color-groups-config';
import { ThemePreview } from './ThemePreview';
import { ColorPicker } from '@/components/ui/color-picker';
import type { CustomTheme, CustomThemeBase30, CustomThemeBase16, CreateCustomThemeInput } from '@/services/customThemesApiClient';
import { getTheme, THEME_LIST } from '@/themes/base46';
import { parseLuaTheme } from '@/themes/base46/parser';
import { generateBase46FromSimple, SIMPLE_PRESETS, type SimpleThemeColors } from '@/themes/color-generator';

interface ThemeEditorDialogProps {
    open: boolean;
    onOpenChange: (open: boolean) => void;
    theme?: CustomTheme | null;
    onSave: (data: CreateCustomThemeInput) => Promise<void>;
    mode: 'create' | 'edit';
}

// Default base30 colors (based on onedark)
const DEFAULT_BASE30: CustomThemeBase30 = {
    white: '#abb2bf',
    darker_black: '#1b1f27',
    black: '#1e222a',
    black2: '#252931',
    one_bg: '#282c34',
    one_bg2: '#353b45',
    one_bg3: '#373b43',
    grey: '#42464e',
    grey_fg: '#565c64',
    grey_fg2: '#6f737b',
    light_grey: '#6f737b',
    red: '#e06c75',
    baby_pink: '#DE8C92',
    pink: '#ff75a0',
    line: '#31353d',
    green: '#98c379',
    vibrant_green: '#7eca9c',
    nord_blue: '#81A1C1',
    blue: '#61afef',
    yellow: '#e7c787',
    sun: '#EBCB8B',
    purple: '#de98fd',
    dark_purple: '#c882e7',
    teal: '#519ABA',
    orange: '#fca2aa',
    cyan: '#a3b8ef',
    statusline_bg: '#22262e',
    lightbg: '#2d3139',
    pmenu_bg: '#61afef',
    folder_bg: '#61afef',
};

// Default base16 colors
const DEFAULT_BASE16: CustomThemeBase16 = {
    base00: '#1e222a',
    base01: '#353b45',
    base02: '#3e4451',
    base03: '#545862',
    base04: '#565c64',
    base05: '#abb2bf',
    base06: '#b6bdca',
    base07: '#c8ccd4',
    base08: '#e06c75',
    base09: '#d19a66',
    base0A: '#e5c07b',
    base0B: '#98c379',
    base0C: '#56b6c2',
    base0D: '#61afef',
    base0E: '#c678dd',
    base0F: '#be5046',
};

// Default simple colors
const DEFAULT_SIMPLE_COLORS: SimpleThemeColors = {
    background: '#1e222a',
    foreground: '#abb2bf',
    accent: '#61afef',
    secondary: '#98c379',
};

export function ThemeEditorDialog({ open, onOpenChange, theme, onSave, mode }: ThemeEditorDialogProps) {
    const { t } = useTranslation();

    // Editor mode: simple or advanced
    const [editorMode, setEditorMode] = useState<'simple' | 'advanced'>('simple');

    // Form state - name is auto-generated from displayName
    const [displayName, setDisplayName] = useState('');
    const [type, setType] = useState<'dark' | 'light'>('dark');
    const [base30, setBase30] = useState<CustomThemeBase30>(DEFAULT_BASE30);
    const [base16, setBase16] = useState<CustomThemeBase16>(DEFAULT_BASE16);
    const [basedOn, setBasedOn] = useState<string | undefined>(undefined);
    const [saving, setSaving] = useState(false);
    const [importText, setImportText] = useState('');

    // Reset form when dialog opens or theme changes
    useEffect(() => {
        if (open) {
            setDisplayName(theme?.displayName || '');
            setType(theme?.type || 'dark');
            setBase30(theme?.base30 || DEFAULT_BASE30);
            setBase16(theme?.base16 || DEFAULT_BASE16);
            setBasedOn(theme?.basedOn || undefined);
            setEditorMode('simple');
            setImportText('');
            setSimpleColors(DEFAULT_SIMPLE_COLORS);
        }
    }, [open, theme]);

    // Simple mode colors
    const [simpleColors, setSimpleColors] = useState<SimpleThemeColors>(DEFAULT_SIMPLE_COLORS);

    // Generate theme from simple colors when they change
    useEffect(() => {
        if (editorMode === 'simple') {
            const generated = generateBase46FromSimple(simpleColors, type);
            setBase30(generated.base_30 as unknown as CustomThemeBase30);
            setBase16(generated.base_16 as unknown as CustomThemeBase16);
        }
    }, [simpleColors, type, editorMode]);

    // Handle simple color change
    const handleSimpleColorChange = useCallback((key: keyof SimpleThemeColors, value: string) => {
        setSimpleColors(prev => ({ ...prev, [key]: value }));
    }, []);

    // Apply preset
    const handleApplyPreset = useCallback(
        (presetKey: string) => {
            const preset = SIMPLE_PRESETS[presetKey as keyof typeof SIMPLE_PRESETS];
            if (preset) {
                const colors = type === 'dark' ? preset.dark : preset.light;
                setSimpleColors(colors);
                if (!displayName) {
                    setDisplayName(preset.name);
                }
                toast.success(t('settings.themeEditor.presetApplied', { name: preset.name }));
            }
        },
        [type, displayName, t]
    );

    // Handle base30 color change
    const handleBase30Change = useCallback((key: string, value: string) => {
        setBase30(prev => ({ ...prev, [key]: value }));
    }, []);

    // Handle base16 color change
    const handleBase16Change = useCallback((key: string, value: string) => {
        setBase16(prev => ({ ...prev, [key]: value }));
    }, []);

    // Clone from built-in theme
    const handleCloneFromTheme = useCallback(
        (themeName: string) => {
            const sourceTheme = getTheme(themeName);
            if (sourceTheme) {
                setBase30(sourceTheme.base_30 as CustomThemeBase30);
                setBase16(sourceTheme.base_16 as CustomThemeBase16);
                setType(sourceTheme.type);
                setBasedOn(themeName);
                setEditorMode('advanced'); // Switch to advanced to show cloned colors
                toast.success(t('settings.themeEditor.cloneSuccess', { name: themeName }));
            }
        },
        [t]
    );

    // Import from Lua
    const handleImportLua = useCallback(() => {
        try {
            const parsed = parseLuaTheme(importText, 'imported');
            if (parsed) {
                setBase30(parsed.base_30 as CustomThemeBase30);
                setBase16(parsed.base_16 as CustomThemeBase16);
                setType(parsed.type);
                if (parsed.name && parsed.name !== 'imported' && !displayName) {
                    setDisplayName(parsed.name);
                }
                setEditorMode('advanced'); // Switch to advanced to show imported colors
                toast.success(t('settings.themeEditor.importSuccess'));
                setImportText('');
            } else {
                toast.error(t('settings.themeEditor.importFailed'));
            }
        } catch (error) {
            toast.error(t('settings.themeEditor.importFailed'));
            console.error('Import error:', error);
        }
    }, [importText, displayName, t]);

    // Export as JSON
    const handleExportJSON = useCallback(() => {
        const internalName = mode === 'edit' && theme?.name ? theme.name : generateInternalName(displayName);
        const exportData = {
            name: internalName,
            displayName,
            type,
            base_30: base30,
            base_16: base16,
        };
        const json = JSON.stringify(exportData, null, 2);
        navigator.clipboard.writeText(json);
        toast.success(t('settings.themeEditor.exportSuccess'));
    }, [mode, theme?.name, displayName, type, base30, base16, t]);

    // Generate internal name from display name
    const generateInternalName = (display: string): string => {
        return display
            .toLowerCase()
            .replace(/[^a-z0-9\s-]/g, '') // Remove special characters
            .replace(/\s+/g, '-') // Replace spaces with hyphens
            .replace(/-+/g, '-') // Replace multiple hyphens with single
            .replace(/^-|-$/g, ''); // Remove leading/trailing hyphens
    };

    // Save theme
    const handleSave = async () => {
        if (!displayName.trim()) {
            toast.error(t('settings.themeEditor.displayNameRequired'));
            return;
        }

        // Auto-generate internal name from display name, or use existing name in edit mode
        const internalName = mode === 'edit' && theme?.name ? theme.name : generateInternalName(displayName);

        if (!internalName) {
            toast.error(t('settings.themeEditor.displayNameRequired'));
            return;
        }

        setSaving(true);
        try {
            await onSave({
                name: internalName,
                displayName,
                type,
                base30,
                base16,
                basedOn,
            });
            onOpenChange(false);
        } catch (error) {
            console.error('Failed to save theme:', error);
            toast.error(error instanceof Error ? error.message : t('settings.themeEditor.saveFailed'));
        } finally {
            setSaving(false);
        }
    };

    // Group themes by type for clone selector
    const darkThemes = useMemo(() => THEME_LIST.filter(t => t.type === 'dark'), []);
    const lightThemes = useMemo(() => THEME_LIST.filter(t => t.type === 'light'), []);

    return (
        <Dialog open={open} onOpenChange={onOpenChange}>
            <DialogContent className="max-w-6xl max-h-[90vh] flex flex-col overflow-hidden">
                <DialogHeader className="shrink-0">
                    <DialogTitle>{mode === 'create' ? t('settings.themeEditor.createTitle') : t('settings.themeEditor.editTitle')}</DialogTitle>
                    <DialogDescription>
                        {mode === 'create' ? t('settings.themeEditor.createDescription') : t('settings.themeEditor.editDescription')}
                    </DialogDescription>
                </DialogHeader>

                <div className="flex gap-4 flex-1 min-h-0 px-5 overflow-auto">
                    {/* Left side: Editor */}
                    <div className="flex-1 flex flex-col min-h-0">
                        {/* Basic Info */}
                        <div className="grid grid-cols-2 gap-3 mb-4">
                            <div className="space-y-1">
                                <Label htmlFor="theme-display-name">{t('settings.themeEditor.displayName')}</Label>
                                <Input
                                    id="theme-display-name"
                                    value={displayName}
                                    onChange={e => setDisplayName(e.target.value)}
                                    placeholder="My Custom Theme"
                                />
                            </div>
                            <div className="space-y-1">
                                <Label htmlFor="theme-type">{t('settings.themeEditor.type')}</Label>
                                <Select value={type} onValueChange={(v: 'dark' | 'light') => setType(v)}>
                                    <SelectTrigger id="theme-type">
                                        <SelectValue />
                                    </SelectTrigger>
                                    <SelectContent>
                                        <SelectItem value="dark">{t('settings.themeEditor.dark')}</SelectItem>
                                        <SelectItem value="light">{t('settings.themeEditor.light')}</SelectItem>
                                    </SelectContent>
                                </Select>
                            </div>
                        </div>

                        {/* Mode Tabs */}
                        <Tabs value={editorMode} onValueChange={v => setEditorMode(v as 'simple' | 'advanced')} className="flex-1 flex flex-col min-h-0">
                            <TabsList className="grid w-full grid-cols-2 mb-3">
                                <TabsTrigger value="simple" className="gap-1.5">
                                    <Sparkles className="h-3.5 w-3.5" />
                                    {t('settings.themeEditor.simpleMode')}
                                </TabsTrigger>
                                <TabsTrigger value="advanced" className="gap-1.5">
                                    <Settings2 className="h-3.5 w-3.5" />
                                    {t('settings.themeEditor.advancedMode')}
                                </TabsTrigger>
                            </TabsList>

                            {/* Simple Mode */}
                            <TabsContent value="simple" className="flex-1 min-h-0 mt-0">
                                <div className="space-y-4">
                                    <p className="text-sm text-muted-foreground">{t('settings.themeEditor.simpleModeDesc')}</p>

                                    {/* Presets */}
                                    <div>
                                        <Label className="mb-2 block">{t('settings.themeEditor.presets')}</Label>
                                        <div className="flex flex-wrap gap-2">
                                            {Object.entries(SIMPLE_PRESETS).map(([key, preset]) => {
                                                const colors = type === 'dark' ? preset.dark : preset.light;
                                                return (
                                                    <button
                                                        key={key}
                                                        onClick={() => handleApplyPreset(key)}
                                                        className="flex items-center gap-2 px-3 py-1.5 rounded-md border border-border hover:bg-muted/50 transition-colors"
                                                    >
                                                        <div className="flex gap-0.5">
                                                            <div className="w-3 h-3 rounded-sm" style={{ backgroundColor: colors.background }} />
                                                            <div className="w-3 h-3 rounded-sm" style={{ backgroundColor: colors.accent }} />
                                                            <div className="w-3 h-3 rounded-sm" style={{ backgroundColor: colors.secondary }} />
                                                        </div>
                                                        <span className="text-sm">{preset.name}</span>
                                                    </button>
                                                );
                                            })}
                                        </div>
                                    </div>

                                    {/* 4 Color Pickers */}
                                    <div className="grid grid-cols-2 gap-4">
                                        <div className="space-y-1.5">
                                            <Label>{t('settings.themeEditor.backgroundColor')}</Label>
                                            <p className="text-xs text-muted-foreground">{t('settings.themeEditor.backgroundColorDesc')}</p>
                                            <ColorPicker value={simpleColors.background} onChange={v => handleSimpleColorChange('background', v)} />
                                        </div>
                                        <div className="space-y-1.5">
                                            <Label>{t('settings.themeEditor.foregroundColor')}</Label>
                                            <p className="text-xs text-muted-foreground">{t('settings.themeEditor.foregroundColorDesc')}</p>
                                            <ColorPicker value={simpleColors.foreground} onChange={v => handleSimpleColorChange('foreground', v)} />
                                        </div>
                                        <div className="space-y-1.5">
                                            <Label>{t('settings.themeEditor.accentColor')}</Label>
                                            <p className="text-xs text-muted-foreground">{t('settings.themeEditor.accentColorDesc')}</p>
                                            <ColorPicker value={simpleColors.accent} onChange={v => handleSimpleColorChange('accent', v)} />
                                        </div>
                                        <div className="space-y-1.5">
                                            <Label>{t('settings.themeEditor.secondaryColor')}</Label>
                                            <p className="text-xs text-muted-foreground">{t('settings.themeEditor.secondaryColorDesc')}</p>
                                            <ColorPicker value={simpleColors.secondary} onChange={v => handleSimpleColorChange('secondary', v)} />
                                        </div>
                                    </div>

                                    <p className="text-xs text-muted-foreground border-t pt-3">{t('settings.themeEditor.switchToAdvanced')}</p>
                                </div>
                            </TabsContent>

                            {/* Advanced Mode */}
                            <TabsContent value="advanced" className="flex-1 min-h-0 mt-0">
                                <Tabs defaultValue="base30" className="flex-1 flex flex-col min-h-0">
                                    <div className="flex items-center gap-3 mb-2">
                                        <TabsList className="grid grid-cols-3 flex-1">
                                            <TabsTrigger value="base30" className="gap-1">
                                                <Palette className="h-3.5 w-3.5" />
                                                {t('settings.themeEditor.uiColors')}
                                            </TabsTrigger>
                                            <TabsTrigger value="base16" className="gap-1">
                                                <Code className="h-3.5 w-3.5" />
                                                {t('settings.themeEditor.syntaxColors')}
                                            </TabsTrigger>
                                            <TabsTrigger value="import" className="gap-1">
                                                <Upload className="h-3.5 w-3.5" />
                                                {t('settings.themeEditor.import')}
                                            </TabsTrigger>
                                        </TabsList>
                                    </div>

                                    {/* Clone from theme */}
                                    <div className="mb-3">
                                        <Select onValueChange={handleCloneFromTheme}>
                                            <SelectTrigger>
                                                <SelectValue placeholder={t('settings.themeEditor.selectTheme')} />
                                            </SelectTrigger>
                                            <SelectContent>
                                                <div className="px-2 py-1 text-xs font-semibold text-muted-foreground">
                                                    {t('settings.themeEditor.darkThemes')}
                                                </div>
                                                {darkThemes.map(theme => (
                                                    <SelectItem key={theme.name} value={theme.name}>
                                                        {theme.displayName}
                                                    </SelectItem>
                                                ))}
                                                <div className="px-2 py-1 text-xs font-semibold text-muted-foreground mt-1">
                                                    {t('settings.themeEditor.lightThemes')}
                                                </div>
                                                {lightThemes.map(theme => (
                                                    <SelectItem key={theme.name} value={theme.name}>
                                                        {theme.displayName}
                                                    </SelectItem>
                                                ))}
                                            </SelectContent>
                                        </Select>
                                    </div>

                                    <TabsContent value="base30" className="flex-1 min-h-0 mt-0">
                                        <OverflowContainer className="h-[280px] pr-3">
                                            <div className="space-y-3">
                                                {BASE30_GROUPS.map(group => (
                                                    <ColorGroup
                                                        key={group.title}
                                                        title={group.title}
                                                        description={group.description}
                                                        colors={group.colors}
                                                        values={base30 as unknown as Record<string, string>}
                                                        onChange={handleBase30Change}
                                                    />
                                                ))}
                                            </div>
                                        </OverflowContainer>
                                    </TabsContent>

                                    <TabsContent value="base16" className="flex-1 min-h-0 mt-0">
                                        <OverflowContainer className="h-[280px] pr-3">
                                            <div className="space-y-3">
                                                {BASE16_GROUPS.map(group => (
                                                    <ColorGroup
                                                        key={group.title}
                                                        title={group.title}
                                                        description={group.description}
                                                        colors={group.colors}
                                                        values={base16 as unknown as Record<string, string>}
                                                        onChange={handleBase16Change}
                                                    />
                                                ))}
                                            </div>
                                        </OverflowContainer>
                                    </TabsContent>

                                    <TabsContent value="import" className="flex-1 min-h-0 mt-0">
                                        <div className="space-y-3">
                                            <div>
                                                <Label>{t('settings.themeEditor.importLua')}</Label>
                                                <Textarea
                                                    value={importText}
                                                    onChange={e => setImportText(e.target.value)}
                                                    placeholder={t('settings.themeEditor.importPlaceholder')}
                                                    className="mt-1 h-32 font-mono text-xs"
                                                />
                                                <Button onClick={handleImportLua} disabled={!importText.trim()} size="sm" className="mt-2">
                                                    <Upload className="h-4 w-4 mr-1" />
                                                    {t('settings.themeEditor.importButton')}
                                                </Button>
                                            </div>
                                            <div className="border-t pt-3">
                                                <Label>{t('settings.themeEditor.exportJSON')}</Label>
                                                <p className="text-xs text-muted-foreground mb-2">{t('settings.themeEditor.exportDescription')}</p>
                                                <Button onClick={handleExportJSON} size="sm" variant="outline">
                                                    <Copy className="h-4 w-4 mr-1" />
                                                    {t('settings.themeEditor.copyJSON')}
                                                </Button>
                                            </div>
                                        </div>
                                    </TabsContent>
                                </Tabs>
                            </TabsContent>
                        </Tabs>
                    </div>

                    {/* Right side: Preview */}
                    <div className="w-80 flex-shrink-0">
                        <Label className="mb-2 block">{t('settings.themeEditor.preview')}</Label>
                        <ThemePreview name={displayName || 'Preview'} type={type} base30={base30} base16={base16} />
                    </div>
                </div>

                <DialogFooter className="shrink-0">
                    <Button variant="outline" onClick={() => onOpenChange(false)}>
                        {t('common.cancel')}
                    </Button>
                    <Button onClick={handleSave} disabled={saving}>
                        {saving ? t('common.saving') : t('common.save')}
                    </Button>
                </DialogFooter>
            </DialogContent>
        </Dialog>
    );
}
