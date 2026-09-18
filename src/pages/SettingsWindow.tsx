import { useState, useEffect, useRef } from 'react';
import i18n from '@/lib/i18n';
import * as Sentry from '@sentry/electron/renderer';
import { Button } from '@/components/ui/button';
import { ErrorBoundary } from '@/components/ErrorBoundary';
import { usePlatformContext } from '@/contexts/usePlatformContext';
import { Win98WindowControls } from '@/components/Win98WindowControls';
import almaIcon from '@/../public/AppIcons/alma.png';
import { useIsWin98Theme } from '@/hooks/useIsWin98Theme';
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
import { PluginsSettings } from '@/components/settings/PluginsSettings';
import { HooksSettings } from '@/components/settings/HooksSettings';
import { WhisperSettings } from '@/components/settings/WhisperSettings';
import { ChannelsSettings } from '@/components/settings/ChannelsSettings';
import { PeopleSettings } from '@/components/settings/PeopleSettings';
import { WebSearchSettings } from '@/components/settings/WebSearchSettings';
import { ImageGenSettings } from '@/components/settings/ImageGenSettings';
import { TTSSettings } from '@/components/settings/TTSSettings';
import { ThemeSettings } from '@/components/settings/ThemeSettings';
import { DataSettings } from '@/components/settings/DataSettings';
import { SecretsSettings } from '@/components/settings/SecretsSettings';
import { UsageSettings } from '@/components/settings/UsageSettings';
import { RTKSavingsSettings } from '@/components/settings/RTKSavingsSettings';
import { ChromeRelaySettings } from '@/components/settings/ChromeRelaySettings';
import { AgentsSettings } from '@/components/settings/AgentsSettings';
import { ActivityRecorderSettings } from '@/components/settings/ActivityRecorderSettings';
import { ComputerUseSettings } from '@/components/settings/ComputerUseSettings';
import { AppshotsSettings } from '@/components/settings/AppshotsSettings';
import { PermissionsSettings } from '@/components/settings/PermissionsSettings';
import { IOSConnectionSettings } from '@/components/settings/IOSConnectionSettings';
import { MobileRelaySettings } from '@/components/settings/MobileRelaySettings';
import { TeamSettings } from '@/components/settings/TeamSettings';
import {
    Bot,
    Cog,
    GitBranch,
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
    X,
    Wand2,
    Image as ImageIcon,
    Brush,
    HardDrive,
    Puzzle,
    BarChart3,
    Webhook,
    Volume2,
    Users,
    MonitorSmartphone,
    Zap,
    Activity,
    Cpu,
    Shield,
    Camera,
    Plug2,
    Smartphone,
    ChevronRight,
    ChevronLeft,
    KeyRound,
} from 'lucide-react';
import { useI18n, useSettings, useTheme } from '@/hooks';
import { usePluginUpdates } from '@/hooks/usePluginUpdates';
import { WindowControls } from '@/components/WindowControls';
import { OpenClawIcon } from '@/components/icons/OpenClawIcon';
import { settingsSyncClient } from '@/lib/settingsSync';
import { resolveSettingsWindowControlMode } from '@/lib/windowChrome';

type SettingsTab = {
    id: string;
    name: string;
    icon: React.ReactNode;
    component: React.ComponentType<{ settings: AppSettings; onUpdate: (updates: Partial<AppSettings>) => void; onNavigateToProviders?: () => void }>;
};

export function SettingsWindow() {
    const { t } = useI18n();
    const { platform, isMac, isIOS } = usePlatformContext();

    const isWin98Theme = useIsWin98Theme();
    const windowControlMode = resolveSettingsWindowControlMode(platform, isWin98Theme);

    // This window always draws its OWN controls on macOS — <WindowControls />
    // below, or <Win98WindowControls /> under the win98 theme. So the native
    // traffic lights must be explicitly hidden, every time.
    //
    // Do not "optimise" this away by reasoning that a `transparent: true`
    // window has no native traffic lights. That holds on some macOS versions
    // and not others: on this machine calling setWindowButtonVisibility(true)
    // produced nothing, while other users got the native set rendered on top of
    // the DOM set — two overlapping rows of buttons in the corner. Asking for
    // them to be hidden is cheap and is true everywhere.
    useEffect(() => {
        if (!isMac) return;
        void window.windowControls?.setTrafficLightsVisible?.(false);
        // Re-assert after paint: the window can be recreated (theme switches
        // rebuild it) and a fresh window starts with its buttons visible.
    }, [isMac, isWin98Theme]);

    // macOS System Settings-style search: filters the section list (and the
    // win98 property-sheet tab strip) by section name + curated keywords.
    const [settingsSearch, setSettingsSearch] = useState('');

    // Searchable keywords per settings section (EN + 中文), matched together
    // with the localized section name. Curated: covers what each pane contains.
    const SETTINGS_SEARCH_KEYWORDS: Record<string, string> = {
        general: 'tool model vision coding agent app icon language default 通用 工具模型 视觉 语言 图标',
        providers: 'api key base url model openai anthropic gemini copilot provider 供应商 密钥 模型',
        agents: 'agent subagent profile crew 智能体 代理',
        channels: 'telegram discord feishu lark weixin wechat bot channel 频道 飞书 微信',
        projects: 'project workspace folder 项目 工作区',
        chat: 'auto compact context memory message stream 聊天 压缩 上下文 记忆',
        'image-generation': 'image generation draw picture 图片 生图 画图',
        'token-savings': 'token savings cost cache rtk 省钱 成本 缓存',
        prompts: 'prompt template 提示词 模板',
        memory: 'memory recall embedding 记忆 召回',
        'activity-recorder': 'activity recorder screen tracking 活动 录制 屏幕',
        'computer-use': 'computer use automation control 电脑操作 自动化',
        appshots: 'appshot screenshot capture 截图 快照',
        'mcp-servers': 'mcp server tool protocol 服务器 工具',
        secrets: 'secret token api key credential env 密钥 令牌 凭证 环境变量',
        skills: 'skill 技能',
        plugins: 'plugin extension install update 插件 扩展 更新',
        hooks: 'hook event 钩子 事件',
        speech: 'speech voice input whisper dictation 语音 输入 听写',
        'text-to-speech': 'tts read aloud voice output 朗读 语音合成',
        people: 'people contact person 联系人 人物',
        'web-search': 'web search engine 搜索 网络搜索',
        'chrome-relay': 'chrome relay browser extension 浏览器 中继',
        'remote-access': 'remote access mobile relay phone 远程 手机 移动',
        'user-interface': 'ui font size density interface appearance 界面 字体 密度 外观',
        'color-scheme': 'theme color dark light scheme win98 主题 颜色 深色 浅色 配色',
        network: 'network proxy http socks 网络 代理',
        keybindings: 'keyboard shortcut hotkey binding 快捷键 键位',
        data: 'data export import backup database 数据 导出 导入 备份',
        permissions: 'permission tool approval allow 权限 批准',
        usage: 'usage statistics tokens cost 用量 统计 花费',
        about: 'about version update release 关于 版本 更新',
    };

    const matchesSettingsSearch = (tab: SettingsTab): boolean => {
        const query = settingsSearch.trim().toLowerCase();
        if (!query) return true;
        const haystack = `${tab.name} ${tab.id} ${SETTINGS_SEARCH_KEYWORDS[tab.id] ?? ''}`.toLowerCase();
        return query.split(/\s+/).every(term => haystack.includes(term));
    };

    const allSettingsTabs: SettingsTab[] = [
        ...(isIOS
            ? [
                  {
                      id: 'ios-connection',
                      name: 'Connection',
                      icon: <Plug2 size={18} strokeWidth={1.6} />,
                      component: IOSConnectionSettings as unknown as SettingsTab['component'],
                  } satisfies SettingsTab,
              ]
            : []),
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
            id: 'agents',
            name: t('settings.agents.title', 'Agents'),
            icon: <GitBranch size={18} strokeWidth={1.6} />,
            component: AgentsSettings,
        },
        {
            id: 'channels',
            name: t('settings.channels.title', 'Channels'),
            icon: <OpenClawIcon size={18} />,
            component: ChannelsSettings,
        },
        {
            id: 'workspace',
            name: t('workspace.title'),
            icon: <FolderOpen size={18} strokeWidth={1.6} />,
            component: WorkspaceSettings as unknown as SettingsTab['component'],
        },
        {
            id: 'chat',
            name: t('settings.chat.title'),
            icon: <MessageCircleMore size={18} strokeWidth={1.6} />,
            component: ChatSettings,
        },
        {
            id: 'imageGen',
            name: t('settings.imageGen.title'),
            icon: <ImageIcon size={18} strokeWidth={1.6} />,
            component: ImageGenSettings,
        },
        {
            id: 'rtkSavings',
            name: t('settings.rtk.title'),
            icon: <Zap size={18} strokeWidth={1.6} />,
            component: RTKSavingsSettings as unknown as SettingsTab['component'],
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
            id: 'activity',
            name: 'Activity Recorder',
            icon: <Activity size={18} strokeWidth={1.6} />,
            component: ActivityRecorderSettings,
        },
        {
            id: 'computer-use',
            name: 'Computer Use',
            icon: <Cpu size={18} strokeWidth={1.6} />,
            component: ComputerUseSettings,
        },
        {
            id: 'appshots',
            name: 'Appshots',
            icon: <Camera size={18} strokeWidth={1.6} />,
            component: AppshotsSettings,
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
            id: 'plugins',
            name: t('settings.plugins.title', 'Plugins'),
            icon: <Puzzle size={18} strokeWidth={1.6} />,
            component: PluginsSettings as unknown as SettingsTab['component'],
        },
        {
            id: 'hooks',
            name: t('settings.hooks.title', 'Hooks'),
            icon: <Webhook size={18} strokeWidth={1.6} />,
            component: HooksSettings as unknown as SettingsTab['component'],
        },
        {
            id: 'whisper',
            name: t('settings.whisper.title'),
            icon: <Mic size={18} strokeWidth={1.6} />,
            component: WhisperSettings,
        },
        {
            id: 'tts',
            name: 'Text-to-Speech',
            icon: <Volume2 size={18} strokeWidth={1.6} />,
            component: TTSSettings,
        },
        {
            id: 'people',
            name: 'People',
            icon: <Users size={18} strokeWidth={1.6} />,
            component: PeopleSettings,
        },
        {
            id: 'websearch',
            name: t('settings.webSearch.title'),
            icon: <Search size={18} strokeWidth={1.6} />,
            component: WebSearchSettings as unknown as SettingsTab['component'],
        },
        {
            id: 'chromeRelay',
            name: 'Chrome Relay',
            icon: <MonitorSmartphone size={18} strokeWidth={1.6} />,
            component: ChromeRelaySettings as unknown as SettingsTab['component'],
        },
        {
            id: 'mobileRelay',
            name: `${t('settings.mobileRelay.title', 'Remote Access')} (Beta)`,
            icon: <Smartphone size={18} strokeWidth={1.6} />,
            component: MobileRelaySettings as unknown as SettingsTab['component'],
        },
        {
            id: 'team',
            name: 'Team',
            icon: <Users size={18} strokeWidth={1.6} />,
            component: TeamSettings as unknown as SettingsTab['component'],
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
            id: 'secrets',
            name: t('settings.secrets.title'),
            icon: <KeyRound size={18} strokeWidth={1.6} />,
            component: SecretsSettings,
        },
        {
            id: 'data',
            name: t('settings.data.title'),
            icon: <HardDrive size={18} strokeWidth={1.6} />,
            component: DataSettings,
        },
        {
            id: 'permissions',
            name: t('settings.permissions.title'),
            icon: <Shield size={18} strokeWidth={1.6} />,
            component: PermissionsSettings as unknown as SettingsTab['component'],
        },
        {
            id: 'usage',
            name: t('settings.usage.title'),
            icon: <BarChart3 size={18} strokeWidth={1.6} />,
            component: UsageSettings as unknown as SettingsTab['component'],
        },
        {
            id: 'about',
            name: t('settings.about.title'),
            icon: <Info size={18} strokeWidth={1.6} />,
            component: AboutSettings,
        },
    ];

    // iOS runs as a thin remote-control client of the alma backend. Almost
    // every Settings tab is fully driven by /api/* and works without
    // modification. Only tabs whose UI explicitly manages the iOS device's
    // own platform state (rather than the backend's) need to hide.
    //
    // - 'permissions': manages macOS-specific TCC permissions of the backend
    //   process. On iOS the device has its own permissions managed via
    //   iOS Settings → Alma, so the tab would be confusing/wrong.
    // - 'mobileRelay': pairs a phone with this desktop; on the phone itself
    //   the equivalent surface is the Connection tab.
    const iosHiddenTabs: ReadonlySet<string> = new Set(['permissions', 'mobileRelay', 'team']);
    const settingsTabs: SettingsTab[] = isIOS ? allSettingsTabs.filter(tab => !iosHiddenTabs.has(tab.id)) : allSettingsTabs;
    const visibleSettingsTabs = settingsTabs.filter(matchesSettingsSearch);

    const [activeTab, setActiveTab] = useState(isIOS ? 'ios-connection' : 'general');
    // Count badge on the Plugins nav item when installed plugins have updates
    const pluginUpdateCount = usePluginUpdates().length;
    // iOS settings drill in like the native Settings app: a root list, then a
    // pushed detail pane with a back chevron.
    const [iosView, setIosView] = useState<'list' | 'detail'>('list');
    // Edge-swipe-back: a rightward swipe that starts at the screen's left edge
    // pops the detail pane, matching the system back gesture.
    const iosSwipe = useRef<{ x: number; y: number; edge: boolean } | null>(null);
    const handleIosTouchStart = (e: React.TouchEvent) => {
        const t0 = e.touches[0];
        iosSwipe.current = { x: t0.clientX, y: t0.clientY, edge: t0.clientX <= 28 };
    };
    const handleIosTouchEnd = (e: React.TouchEvent) => {
        const start = iosSwipe.current;
        iosSwipe.current = null;
        if (!start?.edge) return;
        const t0 = e.changedTouches[0];
        if (t0.clientX - start.x > 70 && Math.abs(t0.clientY - start.y) < 60) {
            setIosView('list');
        }
    };
    const [localSettings, setLocalSettings] = useState<AppSettings>();
    const [hasUnsavedChanges, setHasUnsavedChanges] = useState(false);
    const [isSaving, setIsSaving] = useState(false);

    // Use the new jotai + SWR settings hook
    const { settings, isLoading, updateSettings: saveSettings } = useSettings();
    const { effectiveTheme } = useTheme();

    // Sync settings when loaded
    useEffect(() => {
        if (settings) {
            setLocalSettings(settings);
            setHasUnsavedChanges(false);
        }
    }, [settings]);

    // Restore theme when window is closed without saving (e.g., clicking X button)
    useEffect(() => {
        const handleBeforeUnload = () => {
            if (hasUnsavedChanges && settings) {
                // Restore theme to saved settings
                const savedThemeName = effectiveTheme === 'dark' ? (settings.themeConfig?.darkTheme ?? null) : (settings.themeConfig?.lightTheme ?? null);
                settingsSyncClient.sendThemePreview(savedThemeName);
            }
        };

        window.addEventListener('beforeunload', handleBeforeUnload);
        return () => window.removeEventListener('beforeunload', handleBeforeUnload);
    }, [hasUnsavedChanges, settings, effectiveTheme]);

    // Parse "tab#anchor" format into tab and anchor parts
    const parseTabAnchor = (raw: string): { tab: string; anchor?: string } => {
        const idx = raw.indexOf('#');
        if (idx === -1) return { tab: raw };
        return { tab: raw.slice(0, idx), anchor: raw.slice(idx + 1) };
    };

    const scrollToAnchor = (anchor: string) => {
        // Poll for the element to appear — the tab content may take
        // several frames to mount (especially when the settings window
        // is being opened for the first time).
        let attempts = 0;
        const maxAttempts = 20;
        const tryScroll = () => {
            const el = document.getElementById(anchor);
            if (el) {
                el.scrollIntoView({ behavior: 'smooth', block: 'center' });
                el.classList.add('settings-anchor-highlight');
                setTimeout(() => el.classList.remove('settings-anchor-highlight'), 2000);
                return;
            }
            if (++attempts < maxAttempts) {
                requestAnimationFrame(tryScroll);
            }
        };
        // Start after a short delay to let React commit the new tab
        setTimeout(tryScroll, 50);
    };

    // Fetch the initial tab when the component mounts
    useEffect(() => {
        const fetchInitialTab = async () => {
            if (window.settingsWindow?.getInitialTab) {
                const raw = await window.settingsWindow.getInitialTab();
                if (raw) {
                    const { tab, anchor } = parseTabAnchor(raw);
                    setActiveTab(tab);
                    // Deep link straight into the tab on the phone (e.g.
                    // "Configure Provider" → providers detail pane).
                    if (isIOS) setIosView('detail');
                    if (anchor) scrollToAnchor(anchor);
                }
            }
        };
        fetchInitialTab();
        // eslint-disable-next-line react-hooks/exhaustive-deps -- mount-only; isIOS is fixed for the app's lifetime
    }, []);

    // Listen for tab change requests from main process
    useEffect(() => {
        if (window.settingsWindow && window.settingsWindow.onTabChange) {
            const unsubscribe = window.settingsWindow.onTabChange((raw: string) => {
                const { tab, anchor } = parseTabAnchor(raw);
                setActiveTab(tab);
                if (anchor) scrollToAnchor(anchor);
            });

            return unsubscribe;
        }
    }, []);

    // Listen for in-app navigation requests (e.g. from the Providers page footer)
    useEffect(() => {
        const handler = (e: Event) => {
            const detail = (e as CustomEvent<{ tabId?: string }>).detail;
            if (detail?.tabId) setActiveTab(detail.tabId);
        };
        window.addEventListener('settings:navigate', handler as EventListener);
        return () => window.removeEventListener('settings:navigate', handler as EventListener);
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

    const handleCloseWindow = () => {
        if (hasUnsavedChanges) {
            if (confirm(t('settings.closeConfirm'))) {
                // Restore theme to saved settings before closing
                if (settings) {
                    const savedThemeName = effectiveTheme === 'dark' ? (settings.themeConfig?.darkTheme ?? null) : (settings.themeConfig?.lightTheme ?? null);
                    settingsSyncClient.sendThemePreview(savedThemeName);
                }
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

    const renderActiveTab = () =>
        isLoading ? (
            <div className="flex items-center justify-center h-full">
                <div className="text-center">
                    <div className="animate-spin rounded-full h-8 w-8 border-b-2 border-primary mx-auto mb-4"></div>
                    <p className="text-muted-foreground">{t('settings.loadingSettings')}</p>
                </div>
            </div>
        ) : (
            ActiveComponent &&
            localSettings && (
                <ErrorBoundary
                    key={activeTab}
                    message={t('settings.tabRenderError', 'This settings page failed to load. The error has been reported.')}
                    onError={(error, info) => {
                        Sentry.captureException(error, {
                            tags: { area: 'settings-tab', settingsTab: activeTab },
                            extra: { componentStack: info.componentStack },
                        });
                    }}
                >
                    <ActiveComponent settings={localSettings} onUpdate={handleSettingsUpdate} onNavigateToProviders={() => setActiveTab('providers')} />
                </ErrorBoundary>
            )
        );

    // iOS: native drill-in navigation (root list ⇄ pushed detail) instead of a
    // desktop two-pane window.
    if (isIOS) {
        return (
            <div className="h-screen w-full bg-background text-foreground flex flex-col overflow-hidden">
                <div className="relative flex-1 overflow-hidden">
                    {/* Root list */}
                    <div
                        className="absolute inset-0 flex flex-col"
                        style={{
                            transform: iosView === 'detail' ? 'translateX(-28%)' : 'translateX(0)',
                            transition: 'transform 320ms cubic-bezier(0.32,0.72,0,1)',
                            filter: iosView === 'detail' ? 'brightness(0.96)' : 'none',
                        }}
                        aria-hidden={iosView === 'detail'}
                    >
                        {/* #root already pads env(safe-area-inset-top); only add a small gap here (avoid double inset). */}
                        <div className="flex items-end justify-between px-5 pb-2 pt-3">
                            <h1 className="text-[28px] font-bold tracking-tight">{t('settings.title', 'Settings')}</h1>
                            <button onClick={handleCloseWindow} className="px-1 pb-1 text-[15px] font-medium text-primary active:opacity-50">
                                {t('common.done', 'Done')}
                            </button>
                        </div>
                        <div className="flex-1 overflow-y-auto px-4 pb-[max(1rem,env(safe-area-inset-bottom))]">
                            <div className="mt-2 overflow-hidden rounded-2xl bg-muted/40">
                                {settingsTabs.map((tab, i) => (
                                    <button
                                        key={tab.id}
                                        onClick={() => {
                                            setActiveTab(tab.id);
                                            setIosView('detail');
                                        }}
                                        className={`flex w-full items-center gap-3 px-4 py-3.5 text-left ${
                                            i !== 0 ? 'border-t border-border/50' : ''
                                        } active:bg-muted`}
                                    >
                                        <span className="flex h-7 w-7 items-center justify-center text-muted-foreground">{tab.icon}</span>
                                        <span className="flex-1 text-left text-[15px] font-medium">{tab.name}</span>
                                        {tab.id === 'plugins' && pluginUpdateCount > 0 && (
                                            <span className="flex h-4 min-w-4 items-center justify-center rounded-full bg-primary/15 px-1 text-[10px] font-semibold text-primary">
                                                {pluginUpdateCount}
                                            </span>
                                        )}
                                        <ChevronRight size={17} className="text-muted-foreground/60" />
                                    </button>
                                ))}
                            </div>
                        </div>
                    </div>

                    {/* Pushed detail */}
                    <div
                        className="absolute inset-0 flex flex-col bg-background"
                        onTouchStart={handleIosTouchStart}
                        onTouchEnd={handleIosTouchEnd}
                        style={{
                            transform: iosView === 'detail' ? 'translateX(0)' : 'translateX(100%)',
                            transition: 'transform 320ms cubic-bezier(0.32,0.72,0,1)',
                            boxShadow: iosView === 'detail' ? '-8px 0 24px rgba(0,0,0,0.12)' : 'none',
                        }}
                    >
                        {/* Nav bar — #root already pads the safe-area top; only add a small gap. */}
                        <div className="flex items-center gap-1 border-b border-border px-2 pb-2 pt-3">
                            <button onClick={() => setIosView('list')} className="flex items-center gap-0.5 py-1 pl-1 pr-2 text-primary active:opacity-50">
                                <ChevronLeft size={22} />
                                <span className="text-[15px]">{t('settings.title', 'Settings')}</span>
                            </button>
                            <div className="flex-1 truncate text-center text-[15px] font-semibold">{activeTabConfig?.name}</div>
                            <div className="w-[76px]" />
                        </div>
                        <div key={activeTab} className="flex-1 overflow-y-auto px-5 pb-[max(1.5rem,env(safe-area-inset-bottom))] pt-3">
                            {renderActiveTab()}
                        </div>
                    </div>
                </div>
            </div>
        );
    }

    return (
        <div className={`settings-shell h-screen bg-transparent flex relative overflow-hidden ${isMac ? 'rounded-[26px]' : ''}`}>
            {/* Background layer for transparent windows */}
            <div className={`absolute inset-0 bg-background ${isMac ? 'rounded-[26px]' : ''}`} />
            {/* Windows/Linux: the window is frameless and opaque, and it opens
                over the main window with the same background — without an edge
                of its own the two run together (Windows user screenshot). One
                hairline inside the bounds is the whole frame; macOS has the
                system shadow and corners, win98 paints its own bevel. */}
            {!isMac && !isWin98Theme && <div className="pointer-events-none absolute inset-0 z-20 ring-1 ring-inset ring-border" />}

            {/* Sidebar (match main window visual style). Radius must stay
                calc(26px − m-2 gutter) so its corner arc is concentric with the
                window's rounded-[26px] — the gutter is rem-based (scales with
                the UI font-size setting) while the window radius is fixed px,
                so a hardcoded inner radius reads tighter at the corners. */}
            {!isWin98Theme && (
                <div
                    className={`m-2 w-64 min-w-[200px] max-w-[200px] flex flex-col shrink-0 relative z-10 overflow-hidden h-[calc(100vh-1rem)]
                bg-white/80 dark:bg-sidebar/80 backdrop-blur-sm shadow-lg
                border border-white/30 dark:border-white/20
                ${isMac ? 'rounded-[calc(26px_-_0.5rem)] before:absolute before:inset-0 before:rounded-[calc(26px_-_0.5rem)] before:bg-gradient-to-r before:from-white/20 before:via-transparent before:to-transparent before:pointer-events-none dark:before:hidden after:absolute after:left-0 after:w-[1px] after:top-[1px] after:h-[calc(100%-2px)] after:bg-gradient-to-b after:from-white/40 after:via-white/10 after:to-transparent after:pointer-events-none dark:after:bg-[linear-gradient(180deg,rgba(255,255,255,0)_0%,rgba(255,255,255,0.24)_20%,rgba(255,255,255,0.06)_68%,rgba(255,255,255,0)_100%)]' : 'rounded-md'}`}
                >
                    {/* Drag region. sidebar-titlebar-strip: win98 theme hook — joins
                    the full-width navy title bar; the pinned window title shows
                    only under the win98 theme (win98.css). */}
                    <div className="sidebar-titlebar-strip h-12" style={{ WebkitAppRegion: 'drag' } as React.CSSProperties} />

                    {/* macOS System Settings-style search over the section list */}
                    <div className="px-3 pb-2" style={{ WebkitAppRegion: 'no-drag' } as React.CSSProperties}>
                        <div className="relative">
                            <Search size={13} className="absolute left-2.5 top-1/2 -translate-y-1/2 text-muted-foreground pointer-events-none" />
                            <input
                                type="text"
                                value={settingsSearch}
                                onChange={e => setSettingsSearch(e.target.value)}
                                placeholder={t('settings.searchSettings')}
                                className="w-full h-7 rounded-md bg-muted/70 pl-8 pr-7 text-sm outline-none placeholder:text-muted-foreground focus:ring-2 focus:ring-ring/40"
                            />
                            {settingsSearch && (
                                <button
                                    type="button"
                                    onClick={() => setSettingsSearch('')}
                                    className="absolute right-1.5 top-1/2 -translate-y-1/2 text-muted-foreground hover:text-foreground"
                                    aria-label={i18n.t('common.clear')}
                                >
                                    <X size={12} />
                                </button>
                            )}
                        </div>
                    </div>

                    {/* Navigation menu */}
                    <div className="flex-1 overflow-y-auto" style={{ WebkitAppRegion: 'no-drag' } as React.CSSProperties}>
                        {visibleSettingsTabs.length === 0 && <div className="px-6 py-4 text-sm text-muted-foreground">—</div>}
                        {visibleSettingsTabs.map(tab => {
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
                                    <span className="flex-1 leading-tight text-left">{tab.name}</span>
                                    {tab.id === 'plugins' && pluginUpdateCount > 0 && (
                                        <span className="flex h-4 min-w-4 items-center justify-center rounded-full bg-primary/15 px-1 text-[10px] font-semibold text-primary">
                                            {pluginUpdateCount}
                                        </span>
                                    )}
                                </button>
                            );
                        })}
                    </div>
                </div>
            )}

            {/* Main content area (same background as main) */}
            <div className="flex-1 min-w-0 flex flex-col overflow-hidden relative z-10">
                {/* Content header. desktop-title-bar is a themed hook (no styles
                    of its own) — the win98 theme paints it as a classic navy
                    title bar (win98.css). */}
                <div className="desktop-title-bar relative border-b border-border px-6 py-4" style={{ WebkitAppRegion: 'drag' } as React.CSSProperties}>
                    {/* This window is `transparent: true` on macOS, and a transparent
                        window has NO native traffic lights — `setWindowButtonVisibility`
                        is a no-op on it (verified: calling it with `true` produces
                        nothing). So the DOM controls are the ONLY ones this window can
                        ever have, and they must render for every non-win98 theme, not
                        just when win98 is configured somewhere. Gating them on the win98
                        config is what repeatedly left plain-theme users with a settings
                        window that cannot be closed. The win98 theme draws its own. */}
                    {windowControlMode === 'standard-dom' && isMac && (
                        <div className="fixed left-5 top-5 z-[70]" style={{ WebkitAppRegion: 'no-drag' } as React.CSSProperties}>
                            <WindowControls />
                        </div>
                    )}
                    <span className="win98-window-title hidden fixed left-2 top-0 z-[60] pointer-events-none" aria-hidden>
                        <img src={almaIcon} alt="" className="win98-title-icon" />
                        {t('settings.title')}
                    </span>
                    {windowControlMode === 'retro-dom' && (
                        <div className="absolute right-1.5 top-1/2 -translate-y-1/2 z-50">
                            <Win98WindowControls />
                        </div>
                    )}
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
                            {windowControlMode === 'standard-dom' && !isMac && platform !== 'connected' && <WindowControls />}
                        </div>
                    </div>
                </div>

                {/* Windows 98: the nav renders as a classic multirow property-sheet
                    tab strip across the top (98.css menu[role=tablist].multirows). */}
                {isWin98Theme && (
                    <div className="win98-tab-strip" role="tablist" aria-orientation="horizontal">
                        <input
                            type="text"
                            value={settingsSearch}
                            onChange={e => setSettingsSearch(e.target.value)}
                            placeholder={t('settings.searchSettings')}
                            className="win98-tab-search"
                        />
                        {visibleSettingsTabs.map(tab => (
                            <button
                                key={tab.id}
                                role="presentation"
                                className={activeTab === tab.id ? 'win98-tab win98-tab-active' : 'win98-tab'}
                                onClick={() => setActiveTab(tab.id)}
                            >
                                {tab.name}
                                {tab.id === 'plugins' && pluginUpdateCount > 0 ? ` (${pluginUpdateCount})` : ''}
                            </button>
                        ))}
                    </div>
                )}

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
                            // Per-tab error boundary: a render crash in one settings tab must
                            // never black out the whole settings window (previously there was no
                            // boundary, so any throw left an unrecoverable blank screen). Keyed by
                            // activeTab so the boundary resets when the user switches tabs, and the
                            // caught error is reported so the underlying cause is diagnosable.
                            <ErrorBoundary
                                key={activeTab}
                                message={t('settings.tabRenderError', 'This settings page failed to load. The error has been reported.')}
                                onError={(error, info) => {
                                    Sentry.captureException(error, {
                                        tags: { area: 'settings-tab', settingsTab: activeTab },
                                        extra: { componentStack: info.componentStack },
                                    });
                                }}
                            >
                                <ActiveComponent
                                    settings={localSettings}
                                    onUpdate={handleSettingsUpdate}
                                    onNavigateToProviders={() => setActiveTab('providers')}
                                />
                            </ErrorBoundary>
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
