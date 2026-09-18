import React, { useState } from 'react';
import { Card } from '@/components/ui/card';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import { AppSettings } from '@/types';
import { RotateCcw, X } from 'lucide-react';
import { useI18n } from '@/hooks';
import { usePlatformContext } from '@/contexts/usePlatformContext';

interface KeybindingSettingsProps {
    settings: AppSettings;
    onUpdate: (updates: Partial<AppSettings>) => void;
}

interface KeybindingConfig {
    id: keyof AppSettings['keybindings'];
    label: string;
    description: string;
    defaultValue: string;
}

export function KeybindingSettings({ settings, onUpdate }: KeybindingSettingsProps) {
    const { t } = useI18n();
    const [recordingKey, setRecordingKey] = useState<string | null>(null);
    const { platform } = usePlatformContext();

    const keybindingConfigs: KeybindingConfig[] = [
        {
            id: 'newChatThread',
            label: t('settings.keybindings.newChatThread.label'),
            description: t('settings.keybindings.newChatThread.description'),
            defaultValue: platform === 'darwin' ? 'Cmd+N' : 'Ctrl+N',
        },
        {
            id: 'quickChat',
            label: 'Quick Chat',
            description: 'Open quick chat overlay window',
            defaultValue: platform === 'darwin' ? 'Cmd+Shift+Space' : 'Ctrl+Shift+Space',
        },
        {
            id: 'searchThreads',
            label: 'Open Search',
            description: 'Open thread search modal',
            defaultValue: platform === 'darwin' ? 'Cmd+F' : 'Ctrl+F',
        },
        {
            id: 'sendMessage',
            label: t('settings.keybindings.sendMessage.label'),
            description: t('settings.keybindings.sendMessage.description'),
            defaultValue: 'Enter',
        },
        {
            id: 'openSettings',
            label: t('settings.keybindings.openSettings.label'),
            description: t('settings.keybindings.openSettings.description'),
            defaultValue: platform === 'darwin' ? 'Cmd+,' : 'Ctrl+,',
        },
        {
            id: 'toggleSidebar',
            label: t('settings.keybindings.toggleSidebar.label'),
            description: t('settings.keybindings.toggleSidebar.description'),
            defaultValue: platform === 'darwin' ? 'Cmd+B' : 'Ctrl+B',
        },
        {
            id: 'toggleWhisper',
            label: t('settings.keybindings.toggleWhisper.label'),
            description: t('settings.keybindings.toggleWhisper.description'),
            defaultValue: platform === 'darwin' ? 'Cmd+Shift+V' : 'Ctrl+Shift+V',
        },
        {
            id: 'nextThread',
            label: t('settings.keybindings.nextThread.label'),
            description: t('settings.keybindings.nextThread.description'),
            defaultValue: 'Ctrl+Tab',
        },
        {
            id: 'previousThread',
            label: t('settings.keybindings.previousThread.label'),
            description: t('settings.keybindings.previousThread.description'),
            defaultValue: 'Ctrl+Shift+Tab',
        },
        {
            id: 'goBack',
            label: t('settings.keybindings.goBack.label'),
            description: t('settings.keybindings.goBack.description'),
            defaultValue: platform === 'darwin' ? 'Cmd+[' : 'Ctrl+[',
        },
        {
            id: 'goForward',
            label: t('settings.keybindings.goForward.label'),
            description: t('settings.keybindings.goForward.description'),
            defaultValue: platform === 'darwin' ? 'Cmd+]' : 'Ctrl+]',
        },
    ];

    const handleKeybindingUpdate = async (key: keyof AppSettings['keybindings'], value: string) => {
        onUpdate({
            keybindings: {
                ...settings.keybindings,
                [key]: value,
            },
        });

        // Apply the shortcut change immediately for quick chat
        if (key === 'quickChat' && window.quickChatWindow) {
            try {
                await window.quickChatWindow.updateShortcut(value);
            } catch (error) {
                console.error('Failed to update quick chat shortcut:', error);
            }
        }
    };

    const handleKeyRecord = (keybindingId: string) => {
        setRecordingKey(keybindingId);
    };

    const handleKeyDown = (event: React.KeyboardEvent, keybindingId: keyof AppSettings['keybindings']) => {
        if (recordingKey !== keybindingId) return;

        event.preventDefault();
        event.stopPropagation();

        // Handle Escape key to cancel recording
        if (event.key === 'Escape') {
            setRecordingKey(null);
            return;
        }

        // Handle Backspace/Delete to clear the keybinding
        if (event.key === 'Backspace' || event.key === 'Delete') {
            handleKeybindingUpdate(keybindingId, '');
            setRecordingKey(null);
            return;
        }

        const modifiers = [];
        if (event.metaKey) modifiers.push('Cmd');
        if (event.ctrlKey) modifiers.push('Ctrl');
        if (event.altKey) modifiers.push('Alt');
        if (event.shiftKey) modifiers.push('Shift');

        // Normalize key names
        let key = event.key;
        if (key === ' ') key = 'Space';
        else if (key.length === 1) key = key.toUpperCase();

        // Don't record modifier keys alone
        if (['Meta', 'Control', 'Alt', 'Shift'].includes(key)) return;

        const keybinding = modifiers.length > 0 ? `${modifiers.join('+')}+${key}` : key;

        handleKeybindingUpdate(keybindingId, keybinding);
        setRecordingKey(null);
    };

    const handleClear = (keybindingId: keyof AppSettings['keybindings']) => {
        handleKeybindingUpdate(keybindingId, '');
    };

    const handleReset = (keybindingId: keyof AppSettings['keybindings']) => {
        const config = keybindingConfigs.find(c => c.id === keybindingId);
        if (config) {
            handleKeybindingUpdate(keybindingId, config.defaultValue);
        }
    };

    const handleResetAll = () => {
        if (confirm(t('settings.keybindings.resetKeybindingConfirm'))) {
            const defaultKeybindings: AppSettings['keybindings'] = {
                newChatThread: platform === 'darwin' ? 'Cmd+N' : 'Ctrl+N',
                quickChat: platform === 'darwin' ? 'Cmd+Shift+Space' : 'Ctrl+Shift+Space',
                searchThreads: platform === 'darwin' ? 'Cmd+F' : 'Ctrl+F',
                sendMessage: 'Enter',
                openSettings: platform === 'darwin' ? 'Cmd+,' : 'Ctrl+,',
                toggleSidebar: platform === 'darwin' ? 'Cmd+B' : 'Ctrl+B',
                toggleWhisper: platform === 'darwin' ? 'Cmd+Shift+V' : 'Ctrl+Shift+V',
                nextThread: 'Ctrl+Tab',
                previousThread: 'Ctrl+Shift+Tab',
                goBack: platform === 'darwin' ? 'Cmd+[' : 'Ctrl+[',
                goForward: platform === 'darwin' ? 'Cmd+]' : 'Ctrl+]',
            };
            onUpdate({ keybindings: defaultKeybindings });
        }
    };

    return (
        <div className="space-y-6">
            {/* Header */}
            <div className="flex items-center justify-end">
                <Button variant="outline" size="sm" onClick={handleResetAll}>
                    <RotateCcw size={16} className="mr-2" />
                    {t('settings.keybindings.resetAll')}
                </Button>
            </div>

            {/* Keybinding configurations */}
            <Card className="p-6">
                <h3 className="text-lg font-medium mb-4">{t('settings.keybindings.shortcuts')}</h3>
                <div className="space-y-4">
                    {keybindingConfigs.map(config => (
                        <div key={config.id} className="flex items-center justify-between p-4 border rounded-lg">
                            <div className="flex-1">
                                <h4 className="font-medium">{config.label}</h4>
                                <p className="text-sm text-muted-foreground">{config.description}</p>
                            </div>
                            <div className="flex items-center gap-2">
                                <Input
                                    value={
                                        recordingKey === config.id
                                            ? t('settings.keybindings.pressKeys')
                                            : settings.keybindings[config.id] || t('settings.keybindings.none')
                                    }
                                    readOnly
                                    onClick={() => handleKeyRecord(config.id)}
                                    onKeyDown={e => handleKeyDown(e, config.id)}
                                    onBlur={() => setRecordingKey(null)}
                                    className={`w-32 text-center cursor-pointer ${recordingKey === config.id ? 'border-blue-500 bg-blue-50 dark:bg-blue-900/30' : ''} ${!settings.keybindings[config.id] && recordingKey !== config.id ? 'text-muted-foreground' : ''}`}
                                    placeholder={t('settings.keybindings.clickToRecord')}
                                />
                                {settings.keybindings[config.id] && (
                                    <Button
                                        variant="ghost"
                                        size="sm"
                                        onClick={() => handleClear(config.id)}
                                        className="text-muted-foreground hover:text-foreground"
                                        title={t('settings.keybindings.clear')}
                                    >
                                        <X size={14} />
                                    </Button>
                                )}
                                <Button
                                    variant="ghost"
                                    size="sm"
                                    onClick={() => handleReset(config.id)}
                                    className="text-muted-foreground hover:text-foreground"
                                    title={t('settings.keybindings.resetToDefault')}
                                >
                                    <RotateCcw size={14} />
                                </Button>
                            </div>
                        </div>
                    ))}
                </div>
            </Card>

            {/* Usage notes */}
            <Card className="p-4 border border-blue-200 bg-blue-50/90 dark:border-blue-400/40 dark:bg-blue-500/15 dark:shadow-[inset_0_1px_0_rgba(255,255,255,0.05)]">
                <h4 className="font-medium text-blue-900 dark:text-blue-100 mb-2">{t('settings.keybindings.tips.title')}</h4>
                <ul className="text-sm text-blue-800 dark:text-blue-100/80 space-y-1">
                    <li>• {t('settings.keybindings.tips.clickField')}</li>
                    <li>• {t('settings.keybindings.tips.useModifiers')}</li>
                    <li>• {t('settings.keybindings.tips.escapeToCancel')}</li>
                    <li>• {t('settings.keybindings.tips.backspaceToClear')}</li>
                    <li>• {t('settings.keybindings.tips.systemShortcuts')}</li>
                </ul>
            </Card>
        </div>
    );
}
