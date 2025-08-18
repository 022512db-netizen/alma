import { useState, useEffect } from 'react';
import { Button } from '@/components/ui/button';
import { settingsManager, AppSettings } from '@/lib/settings';
import { GeneralSettings } from '@/components/settings/GeneralSettings';
import { ChatSettings } from '@/components/settings/ChatSettings';
import { UISettings } from '@/components/settings/UISettings';
import { NetworkSettings } from '@/components/settings/NetworkSettings';
import { NewProvidersSettings } from '@/components/settings/NewProvidersSettings';
import { KeybindingSettings } from '@/components/settings/KeybindingSettings';
import { Bot, Cog, Globe, MessageCircleMore, Palette, Keyboard } from 'lucide-react';
import { useI18n } from '@/lib/useI18n';

type SettingsTab = {
    id: string;
    name: string;
    icon: React.ReactNode;
    component: React.ComponentType<{ settings: AppSettings; onUpdate: (updates: Partial<AppSettings>) => void }>;
};

export function SettingsWindow() {
    const { t } = useI18n();

    const settingsTabs: SettingsTab[] = [
        {
            id: 'general',
            name: t('settings.general.title'),
            icon: <Cog size={24} />,
            component: GeneralSettings,
        },
        {
            id: 'providers',
            name: t('settings.providers.title'),
            icon: <Bot size={24} />,
            component: NewProvidersSettings,
        },
        {
            id: 'chat',
            name: t('settings.chat.title'),
            icon: <MessageCircleMore size={24} />,
            component: ChatSettings,
        },
        {
            id: 'ui',
            name: t('settings.ui.title'),
            icon: <Palette size={24} />,
            component: UISettings,
        },
        {
            id: 'network',
            name: t('settings.network.title'),
            icon: <Globe size={24} />,
            component: NetworkSettings,
        },
        {
            id: 'keybindings',
            name: t('settings.keybindings.title'),
            icon: <Keyboard size={24} />,
            component: KeybindingSettings,
        },
    ];
    const [activeTab, setActiveTab] = useState('general');
    const [settings, setSettings] = useState<AppSettings>();
    const [hasUnsavedChanges, setHasUnsavedChanges] = useState(false);
    const [isSaving, setIsSaving] = useState(false);
    const [isLoading, setIsLoading] = useState(true);

    // Listen to settings changes
    useEffect(() => {
        const unsubscribe = settingsManager.addListener(newSettings => {
            setSettings(newSettings);
            setHasUnsavedChanges(false);
            setIsLoading(false);
        });

        return unsubscribe;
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

    // Load settings asynchronously on initialization
    useEffect(() => {
        (async () => {
            const settings = await settingsManager.getSettings();
            setSettings(settings);
            setIsLoading(false);
        })();
    }, []);

    const handleSettingsUpdate = (updates: Partial<AppSettings>) => {
        if (!settings) return;
        const newSettings = { ...settings, ...updates };
        setSettings(newSettings);
        setHasUnsavedChanges(true);
    };

    const handleSave = async () => {
        if (!settings) return;
        try {
            setIsSaving(true);
            await settingsManager.updateSettings(settings);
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
                await settingsManager.resetSettings();
                setHasUnsavedChanges(false);
            } catch (error) {
                console.error('Failed to reset settings:', error);
                alert(t('settings.resetFailed') + ': ' + (error instanceof Error ? error.message : t('common.unknown')));
            }
        }
    };

    const handleExport = () => {
        try {
            const settingsJson = settingsManager.exportSettings();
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
                await settingsManager.importSettings(text);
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
        <div className="h-screen bg-background flex">
            {/* Sidebar */}
            <div className="w-64 min-w-[256px] max-w-[256px] bg-gray-50 border-r border-gray-200 flex flex-col shrink-0">
                <div className="px-6 pt-12 pb-6 border-b border-gray-200" style={{ WebkitAppRegion: 'drag' } as React.CSSProperties}>
                    <h1 className="text-lg font-semibold">{t('settings.title')}</h1>
                </div>

                {/* Navigation menu */}
                <div className="flex-1 overflow-y-auto py-4" style={{ WebkitAppRegion: 'no-drag' } as React.CSSProperties}>
                    {settingsTabs.map(tab => (
                        <button
                            key={tab.id}
                            onClick={() => setActiveTab(tab.id)}
                            className={`w-full flex items-center gap-3 px-6 py-3 text-left transition-colors ${
                                activeTab === tab.id ? 'bg-seiji-50 text-seiji-600 border-r-2 border-seiji-600' : 'text-gray-700 hover:bg-gray-100'
                            }`}
                        >
                            <span className="text-lg">{tab.icon}</span>
                            <span className="font-medium">{tab.name}</span>
                        </button>
                    ))}
                </div>

                {/* Bottom action buttons */}
                <div className="border-t border-gray-200 p-4 space-y-2" style={{ WebkitAppRegion: 'no-drag' } as React.CSSProperties}>
                    <Button variant="outline" size="sm" onClick={handleImport} className="w-full">
                        {t('settings.importSettings')}
                    </Button>
                    <Button variant="outline" size="sm" onClick={handleExport} className="w-full">
                        {t('settings.exportSettings')}
                    </Button>
                    <Button variant="outline" size="sm" onClick={handleReset} className="w-full text-red-600 hover:text-red-700 hover:bg-red-50">
                        {t('settings.resetSettings')}
                    </Button>
                </div>
            </div>

            {/* Main content area */}
            <div className="flex-1 flex flex-col">
                {/* Content header */}
                <div className="border-b border-gray-200 px-6 py-4" style={{ WebkitAppRegion: 'drag' } as React.CSSProperties}>
                    <div className="flex items-center justify-between">
                        <div>
                            <h2 className="text-lg font-semibold flex items-center gap-2">
                                <span>{activeTabConfig?.icon}</span>
                                {activeTabConfig?.name}
                            </h2>
                        </div>
                        {hasUnsavedChanges && (
                            <div className="flex items-center gap-2" style={{ WebkitAppRegion: 'no-drag' } as React.CSSProperties}>
                                <span className="text-sm text-orange-600">{t('settings.unsavedChanges')}</span>
                                <div className="w-2 h-2 bg-orange-500 rounded-full"></div>
                            </div>
                        )}
                    </div>
                </div>

                {/* Settings content */}
                <div className="flex-1 overflow-y-auto p-6" style={{ WebkitAppRegion: 'no-drag' } as React.CSSProperties}>
                    {isLoading ? (
                        <div className="flex items-center justify-center h-full">
                            <div className="text-center">
                                <div className="animate-spin rounded-full h-8 w-8 border-b-2 border-blue-600 mx-auto mb-4"></div>
                                <p className="text-gray-600">{t('settings.loadingSettings')}</p>
                            </div>
                        </div>
                    ) : (
                        ActiveComponent && settings && <ActiveComponent settings={settings} onUpdate={handleSettingsUpdate} />
                    )}
                </div>

                {/* Bottom action bar */}
                <div
                    className="border-t border-gray-200 px-6 py-4 flex items-center justify-between"
                    style={{ WebkitAppRegion: 'no-drag' } as React.CSSProperties}
                >
                    <div className="text-sm text-gray-500">{hasUnsavedChanges ? t('settings.unsavedChanges') : t('settings.allSaved')}</div>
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
