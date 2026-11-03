import { Card } from '@/components/ui/card';
import { Button } from '@/components/ui/button';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select';
import { Checkbox } from '@/components/ui/checkbox';
import { Switch } from '@/components/ui/switch';
import { AppSettings } from '@/types';
import { APP_ICON_SOURCES, useI18n, useProviders } from '@/hooks';
import { usePlatformContext } from '@/contexts/usePlatformContext';
import { ToolModelSelector } from './ToolModelSelector';
import { VisionModelSelector } from './VisionModelSelector';
import { ExternalLink, Check } from 'lucide-react';
import { cn } from '@/lib/utils';

/** Languages selected text can be translated into, each named in itself. */
const TRANSLATE_TARGETS = [
    { code: 'zh-CN', name: '简体中文' },
    { code: 'zh-TW', name: '繁體中文' },
    { code: 'en', name: 'English' },
    { code: 'ja', name: '日本語' },
    { code: 'ko', name: '한국어' },
    { code: 'fr', name: 'Français' },
    { code: 'de', name: 'Deutsch' },
    { code: 'es', name: 'Español' },
];

interface GeneralSettingsProps {
    settings: AppSettings;
    onUpdate: (updates: Partial<AppSettings>) => void;
    onNavigateToProviders?: () => void;
}

export function GeneralSettings({ settings, onUpdate, onNavigateToProviders }: GeneralSettingsProps) {
    const { t, changeLanguage, getCurrentLanguage, getSupportedLanguages } = useI18n();
    const { isMac } = usePlatformContext();
    const { providers } = useProviders();
    const acpProviders = providers.filter(provider => provider.type === 'acp');

    const { isWindows } = usePlatformContext();
    const hideTrayIcon = settings.general.hideTrayIcon === true;
    const handleGeneralUpdate = async (field: keyof AppSettings['general'], value: string | boolean | number) => {
        // Handle auto-start setting via Electron API
        if (field === 'autoStart' && typeof value === 'boolean') {
            try {
                await window.almaApp.setAutoStart(value);
            } catch (error) {
                console.error('Failed to set auto-start:', error);
            }
        }

        // Handle dock icon visibility via Electron API (macOS only)
        if (field === 'hideDockIcon' && typeof value === 'boolean') {
            try {
                await window.almaApp.setDockVisibility(!value);
            } catch (error) {
                console.error('Failed to set dock visibility:', error);
            }
        }

        // Handle tray / menu bar icon visibility via Electron API
        if (field === 'hideTrayIcon' && typeof value === 'boolean') {
            try {
                await window.almaApp.setTrayVisibility(!value);
            } catch (error) {
                console.error('Failed to set tray visibility:', error);
            }
        }

        // Handle app icon change via Electron API
        if (field === 'appIcon' && typeof value === 'string') {
            try {
                await window.almaApp.setAppIcon(value);
            } catch (error) {
                console.error('Failed to set app icon:', error);
            }
        }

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

    const handleToolModelChange = (model: string | undefined) => {
        onUpdate({
            toolModel: {
                ...settings.toolModel,
                model,
            },
        });
    };

    const handleVisionModelChange = (model: string | undefined) => {
        onUpdate({
            visionModel: {
                ...settings.visionModel,
                model,
            },
        });
    };

    const handleVisionModelEnabledChange = (enabled: boolean) => {
        onUpdate({
            visionModel: {
                ...settings.visionModel,
                enabled,
            },
        });
    };

    const handleSecurityUpdate = (field: keyof AppSettings['security'], value: boolean) => {
        onUpdate({
            security: {
                ...settings.security,
                [field]: value,
            },
        });
    };

    const handleCodingAgentChange = (value: string) => {
        onUpdate({
            chat: {
                ...settings.chat,
                coderAgentProviderId: value,
            },
        });
    };

    const availableCodingAgentValues = new Set(['__auto__', '__claude_code__', '__builtin__', ...acpProviders.map(provider => provider.id)]);
    const selectedCodingAgentValue =
        settings.chat?.coderAgentProviderId && availableCodingAgentValues.has(settings.chat.coderAgentProviderId)
            ? settings.chat.coderAgentProviderId
            : '__auto__';

    return (
        <div className="space-y-6">
            {/* Tool Model Settings */}
            <Card id="settings-general-tool-model" className="p-6">
                <h3 className="text-lg font-medium mb-2">{t('settings.toolModel.title')}</h3>
                <div className="text-xs text-muted-foreground mb-4">
                    <p>{t('settings.toolModel.description')}</p>
                    <a
                        href="#"
                        onClick={e => {
                            e.preventDefault();
                            window.systemFile?.openExternal('https://alma.now/docs/settings/general#tool-model');
                        }}
                        className="inline-flex items-center gap-1 mt-1 text-primary hover:text-primary/80 transition-colors"
                    >
                        {t('common.learnMore')}
                        <ExternalLink className="w-3 h-3" />
                    </a>
                </div>
                <ToolModelSelector
                    value={settings.toolModel?.model}
                    onChange={handleToolModelChange}
                    showProviderGuide={true}
                    onNavigateToProviders={onNavigateToProviders}
                />
            </Card>

            {/* Vision Model Settings */}
            <Card id="settings-general-vision-model" className="p-6">
                <div className="flex items-center justify-between gap-4 mb-2">
                    <h3 className="text-lg font-medium">{t('settings.visionModel.title')}</h3>
                    <Switch checked={!!settings.visionModel?.enabled} onCheckedChange={handleVisionModelEnabledChange} />
                </div>
                <p className="text-xs text-muted-foreground mb-4">{t('settings.visionModel.description')}</p>
                {settings.visionModel?.enabled && (
                    <VisionModelSelector
                        value={settings.visionModel?.model}
                        onChange={handleVisionModelChange}
                        showProviderGuide={true}
                        onNavigateToProviders={onNavigateToProviders}
                    />
                )}
            </Card>

            <Card id="settings-general-coding-agent" className="p-6">
                <h3 className="text-lg font-medium mb-2">{t('settings.codingAgent.title')}</h3>
                <p className="text-xs text-muted-foreground mb-4">{t('settings.codingAgent.description')}</p>
                <div className="space-y-4">
                    <div>
                        <label className="block text-sm font-medium mb-2">{t('settings.codingAgent.selectLabel')}</label>
                        <Select value={selectedCodingAgentValue} onValueChange={handleCodingAgentChange}>
                            <SelectTrigger className="w-full">
                                <SelectValue />
                            </SelectTrigger>
                            <SelectContent>
                                <SelectItem value="__auto__">{t('settings.codingAgent.auto')}</SelectItem>
                                <SelectItem value="__claude_code__">{t('settings.codingAgent.claudeCode')}</SelectItem>
                                <SelectItem value="__builtin__">{t('settings.codingAgent.builtin')}</SelectItem>
                                {acpProviders.map(provider => (
                                    <SelectItem key={provider.id} value={provider.id}>
                                        {provider.name}
                                    </SelectItem>
                                ))}
                            </SelectContent>
                        </Select>
                    </div>

                    <div className="space-y-1 text-xs text-muted-foreground">
                        <p>{t('settings.codingAgent.autoDesc')}</p>
                        <p>{t('settings.codingAgent.claudeCodeDesc')}</p>
                        <p>{t('settings.codingAgent.builtinDesc')}</p>
                        <p>{t('settings.codingAgent.acpProviderDesc')}</p>
                    </div>

                    <div className="flex items-center justify-between gap-3 rounded-md border border-border/50 px-3 py-2">
                        <p className="text-xs text-muted-foreground">
                            {acpProviders.length > 0
                                ? `${t('settings.codingAgent.acpProviderGroup')}: ${acpProviders.length}`
                                : t('settings.codingAgent.noAcpProviders')}
                        </p>
                        {onNavigateToProviders && (
                            <Button variant="outline" size="sm" onClick={onNavigateToProviders}>
                                {t('settings.codingAgent.manageProviders')}
                            </Button>
                        )}
                    </div>
                </div>
            </Card>

            {/* Language Settings */}
            <Card id="settings-general-language" className="p-6">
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
                    <div>
                        <label className="block text-sm font-medium mb-2">{t('settings.translateTo.title')}</label>
                        <p className="text-xs text-muted-foreground mb-2">{t('settings.translateTo.description')}</p>
                        <Select value={settings.general.translateTo ?? 'auto'} onValueChange={v => handleGeneralUpdate('translateTo', v)}>
                            <SelectTrigger className="w-full">
                                <SelectValue />
                            </SelectTrigger>
                            <SelectContent>
                                <SelectItem value="auto">{t('settings.translateTo.auto')}</SelectItem>
                                {TRANSLATE_TARGETS.map(target => (
                                    <SelectItem key={target.code} value={target.code}>
                                        {target.name}
                                    </SelectItem>
                                ))}
                            </SelectContent>
                        </Select>
                    </div>
                </div>
            </Card>

            {/* App Icon */}
            <Card id="settings-general-app-icon" className="p-6">
                <h3 className="text-lg font-medium mb-4">{t('settings.appIcon.title')}</h3>
                <p className="text-xs text-muted-foreground mb-4">{t('settings.appIcon.description')}</p>
                <div className="flex gap-4">
                    {[
                        { key: 'default', src: APP_ICON_SOURCES.default, label: t('settings.generalUi.iconDefault') },
                        { key: 'alt1', src: APP_ICON_SOURCES.alt1, label: t('settings.generalUi.iconAlt') },
                    ].map(icon => {
                        const isSelected = (settings.general.appIcon ?? 'default') === icon.key;
                        return (
                            <button
                                key={icon.key}
                                onClick={() => handleGeneralUpdate('appIcon', icon.key)}
                                className={cn(
                                    'relative flex flex-col items-center gap-2 rounded-lg border-2 p-3 transition-colors',
                                    isSelected ? 'border-primary bg-primary/5' : 'border-border hover:border-primary/50'
                                )}
                            >
                                <img src={icon.src} alt={icon.label} className="h-16 w-16 rounded-xl" />
                                <span className="text-xs font-medium">{icon.label}</span>
                                {isSelected && (
                                    <div className="absolute -right-1.5 -top-1.5 flex h-5 w-5 items-center justify-center rounded-full bg-primary text-primary-foreground">
                                        <Check className="h-3 w-3" />
                                    </div>
                                )}
                            </button>
                        );
                    })}
                </div>
            </Card>

            {/* Windows shell for the Bash tool */}
            {isWindows && (
                <Card className="p-6">
                    <h3 className="text-lg font-medium mb-4">{t('settings.windowsShell.title')}</h3>
                    <p className="text-xs text-muted-foreground mb-4">{t('settings.windowsShell.description')}</p>
                    <Select value={settings.general.windowsShell ?? 'auto'} onValueChange={v => handleGeneralUpdate('windowsShell', v)}>
                        <SelectTrigger className="w-full">
                            <SelectValue />
                        </SelectTrigger>
                        <SelectContent>
                            <SelectItem value="auto">{t('settings.windowsShell.auto')}</SelectItem>
                            <SelectItem value="gitbash">{t('settings.windowsShell.gitbash')}</SelectItem>
                            <SelectItem value="powershell">{t('settings.windowsShell.powershell')}</SelectItem>
                        </SelectContent>
                    </Select>
                </Card>
            )}

            {/* Startup Settings */}
            <Card id="settings-general-startup" className="p-6">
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
            <Card id="settings-general-window" className="p-6">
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

                    {isMac && (
                        <div>
                            <label className={cn('flex items-center gap-3', hideTrayIcon && 'opacity-50')}>
                                <Checkbox
                                    checked={settings.general.hideDockIcon}
                                    disabled={hideTrayIcon}
                                    onCheckedChange={checked => handleGeneralUpdate('hideDockIcon', checked)}
                                />
                                <span className="text-sm font-medium">{t('settings.window.hideDockIcon')}</span>
                            </label>
                            <p className="text-xs text-muted-foreground ml-7 mt-1">{t('settings.window.hideDockIconDesc')}</p>
                        </div>
                    )}

                    <div>
                        <label className={cn('flex items-center gap-3', isMac && settings.general.hideDockIcon && 'opacity-50')}>
                            <Checkbox
                                checked={hideTrayIcon}
                                disabled={isMac && settings.general.hideDockIcon}
                                onCheckedChange={checked => handleGeneralUpdate('hideTrayIcon', checked)}
                            />
                            <span className="text-sm font-medium">{t(isMac ? 'settings.window.hideMenuBarIcon' : 'settings.window.hideTrayIcon')}</span>
                        </label>
                        <p className="text-xs text-muted-foreground ml-7 mt-1">
                            {t(isMac ? 'settings.window.hideMenuBarIconDesc' : 'settings.window.hideTrayIconDesc')}
                        </p>
                    </div>
                </div>
                <p className="text-xs text-muted-foreground mt-2">{t('settings.window.trayDescription')}</p>
            </Card>

            {/* Quick Chat */}
            <Card id="settings-general-quick-chat" className="p-6">
                <h3 className="text-lg font-medium mb-4">{t('settings.quickChat.title')}</h3>
                <div className="space-y-4">
                    <label className="flex items-center gap-3">
                        <Checkbox
                            checked={settings.general.quickChatHideOnBlur}
                            onCheckedChange={checked => handleGeneralUpdate('quickChatHideOnBlur', checked)}
                        />
                        <span className="text-sm font-medium">{t('settings.quickChat.hideOnBlur')}</span>
                    </label>
                    <p className="text-xs text-muted-foreground ml-7">{t('settings.quickChat.hideOnBlurDesc')}</p>

                    <label className="flex items-center gap-3">
                        <Checkbox
                            checked={settings.general.quickChatInjectScreenContext !== false}
                            onCheckedChange={checked => handleGeneralUpdate('quickChatInjectScreenContext', !!checked)}
                        />
                        <span className="text-sm font-medium">{t('settings.generalUi.injectScreenContext')}</span>
                    </label>
                    <p className="text-xs text-muted-foreground ml-7">{t('settings.generalUi.injectScreenContextDesc')}</p>

                    <label className="flex items-center gap-3">
                        <Checkbox
                            checked={!!settings.general.quickChatClickThroughDefault}
                            onCheckedChange={checked => handleGeneralUpdate('quickChatClickThroughDefault', !!checked)}
                        />
                        <span className="text-sm font-medium">{t('settings.generalUi.ambientMode')}</span>
                    </label>
                    <p className="text-xs text-muted-foreground ml-7">{t('settings.generalUi.ambientModeDesc')}</p>
                </div>
            </Card>

            {/* herdr agent notifications */}
            <Card id="settings-general-herdr-notifications" className="p-6">
                <h3 className="text-lg font-medium mb-4">{t('herdr.notify.settingTitle')}</h3>
                <div className="flex items-center justify-between">
                    <div className="flex-1 mr-4">
                        <span className="text-sm font-medium">{t('herdr.notify.setting')}</span>
                        <p className="text-xs text-muted-foreground mt-1">{t('herdr.notify.settingDesc')}</p>
                    </div>
                    <Switch
                        checked={settings.general.herdrNotifications !== false}
                        onCheckedChange={checked => handleGeneralUpdate('herdrNotifications', checked)}
                    />
                </div>
            </Card>

            {/* Permission Request */}
            <Card id="settings-general-permissions" className="p-6">
                <h3 className="text-lg font-medium mb-4">{t('settings.general.permissionRequest.title')}</h3>
                <div className="space-y-4">
                    <div className="flex items-center justify-between">
                        <div className="flex-1 mr-4">
                            <span className="text-sm font-medium">{t('settings.general.permissionRequest.autoApprove')}</span>
                            <p className="text-xs text-muted-foreground mt-1">{t('settings.general.permissionRequest.autoApproveDesc')}</p>
                        </div>
                        <Switch
                            checked={settings.security?.autoApproveToolRequests ?? false}
                            onCheckedChange={checked => handleSecurityUpdate('autoApproveToolRequests', checked)}
                        />
                    </div>
                </div>
            </Card>

            {/* Privacy / Analytics */}
            <Card id="settings-general-analytics" className="p-6">
                <h3 className="text-lg font-medium mb-4">{t('settings.general.analytics.title')}</h3>
                <div className="space-y-4">
                    <div className="flex items-center justify-between">
                        <div className="flex-1 mr-4">
                            <span className="text-sm font-medium">{t('settings.general.analytics.enable')}</span>
                            <p className="text-xs text-muted-foreground mt-1">{t('settings.general.analytics.enableDesc')}</p>
                        </div>
                        <Switch
                            checked={settings.general.analyticsEnabled !== false}
                            onCheckedChange={checked => handleGeneralUpdate('analyticsEnabled', checked)}
                        />
                    </div>
                </div>
            </Card>
        </div>
    );
}
