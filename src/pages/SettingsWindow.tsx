import { useState, useEffect } from 'react';
import { Button } from '@/components/ui/button';
import { AppSettings } from '@/types';
import { GeneralSettings } from '@/components/settings/GeneralSettings';
import { ChatSettings } from '@/components/settings/ChatSettings';
import { UISettings } from '@/components/settings/UISettings';
import { NetworkSettings } from '@/components/settings/NetworkSettings';
import { NewProvidersSettings } from '@/components/settings/NewProvidersSettings';
import { KeybindingSettings } from '@/components/settings/KeybindingSettings';
import { AboutSettings } from '@/components/settings/AboutSettings';
import { MemorySettings } from '@/components/settings/MemorySettings';
import { WorkspaceSettings } from '@/components/settings/WorkspaceSettings';
import { MCPSettings } from '@/components/mcp';
import { PromptsSettings } from '@/components/settings/PromptsSettings';
import { SkillsSettings } from '@/components/settings/SkillsSettings';
import { WhisperSettings } from '@/components/settings/WhisperSettings';
import { WebSearchSettings } from '@/components/settings/WebSearchSettings';
import { ThemeSettings } from '@/components/settings/ThemeSettings';
import {
    Bot,
    Cog,
    Globe,
    MessageCircleMore,
    Palette,
    Keyboard,
    Info,
    Brain,
    Plug,
    FolderOpen,
    Sparkles,
    Mic,
    Search,
    Wand2,
    Brush,
    MoreHorizontal,
    Download,
    Upload,
    RotateCcw,
} from 'lucide-react';
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover';
import { useI18n, useSettings } from '@/hooks';
import { WindowControls } from '@/components/WindowControls';

type SettingsTab = {
    id: string;
    name: string;
    icon: React.ReactNode;
    component: React.ComponentType<{ settings: AppSettings; onUpdate: (updates: Partial<AppSettings>) => void; onNavigateToProviders?: () => void }>;
};

export function SettingsWindow() {
    const { t } = useI18n();
    const [platform, setPlatform] = useState<string>('win32');

    useEffect(() => {
        if (window.platform) {
            window.platform.get().then(p => setPlatform(p));
        }
    }, []);

    const isMac = platform === 'darwin';

    const settingsTabs: SettingsTab[] = [
        {
            id: 'general',
            name: t('settings.general.title'),
            icon: <Cog size={18} strokeWidth={1.6} />,
            component: GeneralSettings,
        },
        {
            id: 'providers',
            name: t('settings.providers.title'),
            icon: <Bot size={18} strokeWidth={1.6} />,
            component: NewProvidersSettings,
        },
        {
            id: 'chat',
            name: t('settings.chat.title'),
            icon: <MessageCircleMore size={18} strokeWidth={1.6} />,
            component: ChatSettings,
        },
        {
            id: 'prompts',
            name: t('settings.prompts.title'),
            icon: <Sparkles size={18} strokeWidth={1.6} />,
            component: PromptsSettings as unknown as SettingsTab['component'],
        },
        {
            id: 'memory',
            name: t('settings.memory.title'),
            icon: <Brain size={18} strokeWidth={1.6} />,
            component: MemorySettings,
        },
        {
            id: 'mcp',
            name: t('settings.mcp.title'),
            icon: <Plug size={18} strokeWidth={1.6} />,
            component: MCPSettings as unknown as SettingsTab['component'],
        },
        {
            id: 'skills',
            name: t('settings.skills.title'),
            icon: <Wand2 size={18} strokeWidth={1.6} />,
            component: SkillsSettings as unknown as SettingsTab['component'],
        },
        {
            id: 'workspace',
            name: t('workspace.title'),
            icon: <FolderOpen size={18} strokeWidth={1.6} />,
            component: WorkspaceSettings as unknown as SettingsTab['component'],
        },
        {
            id: 'whisper',
            name: t('settings.whisper.title'),
            icon: <Mic size={18} strokeWidth={1.6} />,
            component: WhisperSettings,
        },
        {
            id: 'websearch',
            name: t('settings.webSearch.title'),
            icon: <Search size={18} strokeWidth={1.6} />,
            component: WebSearchSettings as unknown as SettingsTab['component'],
        },
        {
            id: 'ui',
            name: t('settings.ui.title'),
            icon: <Palette size={18} strokeWidth={1.6} />,
            component: UISettings,
        },
        {
            id: 'themeConfig',
            name: t('settings.themeConfig.title'),
            icon: <Brush size={18} strokeWidth={1.6} />,
            component: ThemeSettings,
        },
        {
            id: 'network',
            name: t('settings.network.title'),
            icon: <Globe size={18} strokeWidth={1.6} />,
            component: NetworkSettings,
        },
        {
            id: 'keybindings',
            name: t('settings.keybindings.title'),
            icon: <Keyboard size={18} strokeWidth={1.6} />,
            component: KeybindingSettings,
        },
        {
            id: 'about',
            name: t('settings.about.title'),
            icon: <Info size={18} strokeWidth={1.6} />,
            component: AboutSettings,
        },
    ];
    const [activeTab, setActiveTab] = useState('general');
    const [localSettings, setLocalSettings] = useState<AppSettings>();
    const [hasUnsavedChanges, setHasUnsavedChanges] = useState(false);
    const [isSaving, setIsSaving] = useState(false);

    // Use the new jotai + SWR settings hook
    const { settings, isLoading, updateSettings: saveSettings, resetSettings: performReset, exportSettings, importSettings } = useSettings();

    // Sync settings when loaded
    useEffect(() => {
        if (settings) {
            setLocalSettings(settings);
            setHasUnsavedChanges(false);
        }
    }, [settings]);

    // Fetch the initial tab when the component mounts
    useEffect(() => {
        const fetchInitialTab = async () => {
            if (window.settingsWindow?.getInitialTab) {
                const tab = await window.settingsWindow.getInitialTab();
                if (tab) {
                    setActiveTab(tab);
                }
            }
        };
        fetchInitialTab();
    }, []);

    // Listen for tab change requests from main process
    useEffect(() => {
        if (window.settingsWindow && window.settingsWindow.onTabChange) {
            const unsubscribe = window.settingsWindow.onTabChange((tab: string) => {
                setActiveTab(tab);
            });

            return unsubscribe;
        }
    }, []);

    const handleSettingsUpdate = (updates: Partial<AppSettings>) => {
        if (!localSettings) return;
        const newSettings = { ...localSettings, ...updates };
        setLocalSettings(newSettings);
        setHasUnsavedChanges(true);
    };

    const handleSave = async () => {
        if (!localSettings) return;
        try {
            setIsSaving(true);
            await saveSettings(localSettings);
            setHasUnsavedChanges(false);
        } catch (error) {
            console.error('Failed to save settings:', error);
            alert(t('settings.saveFailed') + ': ' + (error instanceof Error ? error.message : t('common.unknown')));
        } finally {
            setIsSaving(false);
        }
    };

    const handleReset = async () => {
        if (confirm(t('settings.resetConfirm'))) {
            try {
                await performReset();
                setHasUnsavedChanges(false);
            } catch (error) {
                console.error('Failed to reset settings:', error);
                alert(t('settings.resetFailed') + ': ' + (error instanceof Error ? error.message : t('common.unknown')));
            }
        }
    };

    const handleExport = () => {
        try {
            const settingsJson = exportSettings();
            const blob = new Blob([settingsJson], { type: 'application/json' });
            const url = URL.createObjectURL(blob);

            const a = document.createElement('a');
            a.href = url;
            a.download = `alma-settings-${new Date().toISOString().slice(0, 10)}.json`;
            document.body.appendChild(a);
            a.click();
            document.body.removeChild(a);
            URL.revokeObjectURL(url);
        } catch (error) {
            console.error('Failed to export settings:', error);
            alert(t('settings.exportFailed') + ': ' + (error instanceof Error ? error.message : t('common.unknown')));
        }
    };

    const handleImport = () => {
        const input = document.createElement('input');
        input.type = 'file';
        input.accept = '.json';
        input.onchange = async e => {
            const file = (e.target as HTMLInputElement).files?.[0];
            if (!file) return;

            try {
                const text = await file.text();
                const importedSettings = await importSettings(text);
                // Manually update localSettings to ensure UI updates immediately
                setLocalSettings(importedSettings);
                setHasUnsavedChanges(false);
            } catch (error) {
                console.error('Failed to import settings:', error);
                alert(t('settings.importFailed') + ': ' + (error instanceof Error ? error.message : t('common.unknown')));
            }
        };
        input.click();
    };

    const handleCloseWindow = () => {
        if (hasUnsavedChanges) {
            if (confirm(t('settings.closeConfirm'))) {
                if (window.settingsWindow) {
                    window.settingsWindow.close();
                } else {
                    window.close();
                }
            }
        } else {
            if (window.settingsWindow) {
                window.settingsWindow.close();
            } else {
                window.close();
            }
        }
    };

    const activeTabConfig = settingsTabs.find(tab => tab.id === activeTab);
    const ActiveComponent = activeTabConfig?.component;

    return (
        <div className={`settings-shell h-screen bg-transparent flex relative overflow-hidden ${isMac ? 'rounded-[26px]' : ''}`}>
            {/* Background layer for transparent windows */}
            <div className={`absolute inset-0 bg-slate-100 dark:bg-background ${isMac ? 'rounded-[26px]' : ''}`} />

            {/* Sidebar (match main window visual style) */}
            <div
                className={`m-2 w-64 min-w-[200px] max-w-[200px] flex flex-col shrink-0 relative z-10 overflow-hidden h-[calc(100vh-1rem)]
                bg-white/80 dark:bg-sidebar/80 backdrop-blur-sm shadow-lg
                border border-white/30 dark:border-white/20
                ${isMac ? 'rounded-[18px] before:absolute before:inset-0 before:rounded-[18px] before:bg-gradient-to-r before:from-white/20 before:via-transparent before:to-transparent before:pointer-events-none dark:before:hidden after:absolute after:left-0 after:w-[1px] after:top-[1px] after:h-[calc(100%-2px)] after:bg-gradient-to-b after:from-white/40 after:via-white/10 after:to-transparent after:pointer-events-none dark:after:bg-[linear-gradient(180deg,rgba(255,255,255,0)_0%,rgba(255,255,255,0.24)_20%,rgba(255,255,255,0.06)_68%,rgba(255,255,255,0)_100%)]' : 'rounded-md'}`}
            >
                {/* Drag region */}
                <div className="h-12" style={{ WebkitAppRegion: 'drag' } as React.CSSProperties} />

                {/* Navigation menu */}
                <div className="flex-1 overflow-y-auto" style={{ WebkitAppRegion: 'no-drag' } as React.CSSProperties}>
                    {settingsTabs.map(tab => {
                        const isActive = activeTab === tab.id;
                        return (
                            <button
                                key={tab.id}
                                onClick={() => setActiveTab(tab.id)}
                                className={`w-full flex items-center gap-3 px-6 py-3 text-left text-sm font-medium tracking-tight transition-colors ${
                                    isActive
                                        ? 'border-r-2 border-primary bg-primary/10 text-primary dark:bg-primary/20 dark:text-primary'
                                        : 'text-sidebar-foreground hover:bg-sidebar-accent hover:text-sidebar-accent-foreground'
                                }`}
                            >
                                <span className={`text-base transition-opacity duration-200 ${isActive ? 'opacity-100' : 'opacity-70'}`}>{tab.icon}</span>
                                <span className="leading-tight">{tab.name}</span>
                            </button>
                        );
                    })}
                </div>

                {/* Bottom action menu */}
                <div className="border-t border-border p-4" style={{ WebkitAppRegion: 'no-drag' } as React.CSSProperties}>
                    <Popover>
                        <PopoverTrigger asChild>
                            <Button variant="outline" size="sm" className="w-full gap-2">
                                <MoreHorizontal size={16} />
                                {t('settings.more')}
                            </Button>
                        </PopoverTrigger>
                        <PopoverContent className="w-48 p-1" align="start" side="top">
                            <button
                                onClick={handleImport}
                                className="w-full flex items-center gap-2 px-3 py-2 text-sm rounded-md hover:bg-muted hover:text-foreground transition-colors text-left"
                            >
                                <Upload size={16} />
                                {t('settings.importSettings')}
                            </button>
                            <button
                                onClick={handleExport}
                                className="w-full flex items-center gap-2 px-3 py-2 text-sm rounded-md hover:bg-muted hover:text-foreground transition-colors text-left"
                            >
                                <Download size={16} />
                                {t('settings.exportSettings')}
                            </button>
                            <div className="h-px bg-border my-1" />
                            <button
                                onClick={handleReset}
                                className="w-full flex items-center gap-2 px-3 py-2 text-sm rounded-md text-red-600 hover:bg-red-50 dark:text-red-400 dark:hover:bg-red-950 transition-colors text-left"
                            >
                                <RotateCcw size={16} />
                                {t('settings.resetSettings')}
                            </button>
                        </PopoverContent>
                    </Popover>
                </div>
            </div>

            {/* Main content area (same background as main) */}
            <div className="flex-1 min-w-0 flex flex-col overflow-hidden relative z-10">
                {/* Content header */}
                <div className="border-b border-border px-6 py-4" style={{ WebkitAppRegion: 'drag' } as React.CSSProperties}>
                    <div className="flex items-center justify-between">
                        <div>
                            <h2 className="text-lg font-semibold flex items-center gap-2">
                                <span>{activeTabConfig?.icon}</span>
                                {activeTabConfig?.name}
                            </h2>
                        </div>
                        <div className="flex items-center gap-4" style={{ WebkitAppRegion: 'no-drag' } as React.CSSProperties}>
                            {hasUnsavedChanges && (
                                <div className="flex items-center gap-2">
                                    <span className="text-sm text-orange-600">{t('settings.unsavedChanges')}</span>
                                    <div className="w-2 h-2 bg-orange-500 rounded-full"></div>
                                </div>
                            )}
                            {!isMac && <WindowControls />}
                        </div>
                    </div>
                </div>

                {/* Settings content */}
                <div
                    key={activeTab}
                    className="flex-1 min-w-0 min-h-0 overflow-x-hidden overflow-y-auto p-6"
                    style={{ WebkitAppRegion: 'no-drag' } as React.CSSProperties}
                >
                    {isLoading ? (
                        <div className="flex items-center justify-center h-full">
                            <div className="text-center">
                                <div className="animate-spin rounded-full h-8 w-8 border-b-2 border-primary mx-auto mb-4"></div>
                                <p className="text-muted-foreground">{t('settings.loadingSettings')}</p>
                            </div>
                        </div>
                    ) : (
                        ActiveComponent &&
                        localSettings && (
                            <ActiveComponent settings={localSettings} onUpdate={handleSettingsUpdate} onNavigateToProviders={() => setActiveTab('providers')} />
                        )
                    )}
                </div>

                {/* Bottom action bar */}
                <div
                    className="border-t border-border px-6 py-4 flex items-center justify-between"
                    style={{ WebkitAppRegion: 'no-drag' } as React.CSSProperties}
                >
                    <div className="text-sm text-muted-foreground">{hasUnsavedChanges ? t('settings.unsavedChanges') : t('settings.allSaved')}</div>
                    <div className="flex gap-3">
                        <Button variant="outline" onClick={handleCloseWindow} disabled={isSaving}>
                            {hasUnsavedChanges ? t('common.cancel') : t('common.close')}
                        </Button>
                        <Button onClick={handleSave} disabled={!hasUnsavedChanges || isSaving}>
                            {isSaving ? t('settings.saving') : t('common.save')}
                        </Button>
                    </div>
                </div>
            </div>
        </div>
    );
}
