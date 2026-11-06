import { useEffect, useState, useCallback, useRef } from 'react';
import { HashRouter, Routes, Route, useLocation, useNavigate } from 'react-router-dom';
import { SWRConfig } from 'swr';
import '@/App.css';
import { Main } from '@/pages/Main';
import { Chat } from '@/pages/Chat';
import { DateReferencePage } from '@/pages/DateReferencePage';
import { TeamPage } from '@/pages/TeamPage';
import { AgentsPage } from '@/pages/AgentsPage';
import { SettingsWindow } from '@/pages/SettingsWindow';
import { QuickChat } from '@/pages/QuickChat';
import { PermissionOverlay } from '@/pages/PermissionOverlay';
import { MoreMenuWindow } from '@/pages/MoreMenuWindow';
import { MinesweeperWindow } from '@/pages/MinesweeperWindow';
import { SimulatorWindow } from '@/pages/SimulatorWindow';
import { simulatorDock } from '@/lib/herdr/simulatorLive';
import { isAgentsPath } from '@/lib/herdr/hooks';
import { MinesweeperHelpWindow } from '@/pages/MinesweeperHelpWindow';
import { MinesweeperScoresWindow } from '@/pages/MinesweeperScoresWindow';
import { MinesweeperRecordWindow } from '@/pages/MinesweeperRecordWindow';
import { Layout } from '@/components/Layout';
import { ChatLayout } from '@/components/ChatLayout';
import { HomeAgentBrowsers } from '@/components/artifacts/preview/HomeAgentBrowsers';
import { ThreadGenerationCacheSync } from '@/components/ThreadGenerationCacheSync';
import { PersistentSidebar } from '@/components/PersistentSidebar';
import { InAppMoreMenuHost } from '@/components/InAppMoreMenu';
import { PostHogPageView } from '@/components/PostHogPageView';
import { NavigationHistoryRecorder } from '@/components/HistoryNav';
import { ThemeProvider } from '@/contexts/ThemeContext';
import { TooltipProvider } from '@/components/ui/tooltip';
import { Toaster } from 'sonner';
import { RemoteLaunchNotice } from '@/components/RemoteLaunchNotice';
import { RevealProvider } from '@/contexts/RevealContext';
import { useReveal } from '@/contexts/useRevealContext';
import { useAppshotShortcut } from '@/hooks/useAppshotShortcut';
import { PromptAppsProvider } from '@/contexts/PromptAppsContext';
import { SidebarProvider } from '@/contexts/SidebarContext';
import { UnreadThreadsProvider } from '@/contexts/UnreadThreadsContext';
import { ArtifactPanelProvider } from '@/contexts/ArtifactPanelContext';
import { ArtifactWorkspaceProvider } from '@/contexts/ArtifactWorkspaceContext';
import { ChristmasProvider } from '@/contexts/ChristmasContext';
import { PlatformProvider } from '@/contexts/PlatformContext';
import { PromptAppsModals } from '@/components/prompt-apps/PromptAppsModals';
import { PluginInputBoxModal } from '@/components/PluginInputBoxModal';
import { PluginQuickPickModal } from '@/components/PluginQuickPickModal';
import { PluginConfirmModal } from '@/components/PluginConfirmModal';
import { PluginNotificationListener } from '@/components/PluginNotificationListener';
import { swrConfig } from '@/lib/swr-config';
import { cn } from '@/lib/utils';
import { OnboardingOverlay } from '@/components/OnboardingOverlay';
import { PermissionsScreen } from '@/components/permissions/PermissionsScreen';
import { settingsApiService } from '@/services/settingsApiService';
import { ConditionalPostHogProvider } from '@/components/ConditionalPostHogProvider';
import { TtsDownloadNotifications } from '@/components/tts/TtsDownloadNotifications';
import { ScratchExpiryToasts, ScratchReferencesDialog } from '@/components/references/ScratchReferencesEntry';
import { TimeCluesDialog } from '@/components/references/TimeCluesEntry';
import { WindowCaptureHost } from '@/components/WindowCaptureDialog';

// Component that conditionally renders the persistent sidebar based on route
function MainLayoutWithSidebar() {
    const location = useLocation();
    const showSidebar =
        !location.pathname.startsWith('/settings') &&
        !location.pathname.startsWith('/quick-chat') &&
        !location.pathname.startsWith('/permission-overlay') &&
        !location.pathname.startsWith('/more-menu') &&
        // Minesweeper is its own OS window; Alma's sidebar has no business in it.
        !location.pathname.startsWith('/minesweeper') &&
        // So is a popped-out simulator.
        !location.pathname.startsWith('/simulator/');

    // A popped-out simulator docked back lands beside the agent chat.
    const navigate = useNavigate();
    const pathRef = useRef(location.pathname);
    pathRef.current = location.pathname;
    useEffect(
        () =>
            window.almaSimulator?.onDock(target => {
                simulatorDock.set(target);
                if (!isAgentsPath(pathRef.current)) navigate('/agents');
            }),
        [navigate]
    );

    return (
        <UnreadThreadsProvider>
            {showSidebar && <PersistentSidebar />}
            {showSidebar && <InAppMoreMenuHost />}
            <Routes>
                <Route path="/settings" element={<SettingsWindow />} />
                <Route path="/quick-chat" element={<QuickChat />} />
                <Route path="/permission-overlay" element={<PermissionOverlay />} />
                <Route path="/more-menu" element={<MoreMenuWindow />} />
                <Route path="/minesweeper" element={<MinesweeperWindow />} />
                <Route path="/simulator/:host/:udid" element={<SimulatorWindow />} />
                <Route path="/minesweeper-help" element={<MinesweeperHelpWindow />} />
                <Route path="/minesweeper-scores" element={<MinesweeperScoresWindow />} />
                <Route path="/minesweeper-record" element={<MinesweeperRecordWindow />} />
                <Route
                    path="*"
                    element={
                        <Routes>
                            <Route
                                path="/date/:rangeId"
                                element={
                                    <Layout>
                                        <DateReferencePage />
                                    </Layout>
                                }
                            />
                            <Route
                                path="/team"
                                element={
                                    <Layout>
                                        <TeamPage />
                                    </Layout>
                                }
                            />
                            <Route
                                path="/agents"
                                element={
                                    <Layout>
                                        <AgentsPage />
                                    </Layout>
                                }
                            />
                            <Route
                                path="/agents/:host/screen"
                                element={
                                    <Layout>
                                        <AgentsPage screen />
                                    </Layout>
                                }
                            />
                            <Route
                                path="/agents/:host/:pane"
                                element={
                                    <Layout>
                                        <AgentsPage />
                                    </Layout>
                                }
                            />
                            <Route
                                path="/"
                                element={
                                    <>
                                        <Layout>
                                            <Main />
                                        </Layout>
                                        <HomeAgentBrowsers />
                                    </>
                                }
                            />
                            <Route
                                path="/chat/:threadId"
                                element={
                                    <ChatLayout>
                                        <Chat />
                                    </ChatLayout>
                                }
                            />
                            <Route
                                path="/chat"
                                element={
                                    <ChatLayout>
                                        <Chat />
                                    </ChatLayout>
                                }
                            />
                        </Routes>
                    }
                />
            </Routes>
        </UnreadThreadsProvider>
    );
}

// Secondary windows (more-menu, settings, quick-chat, permission-overlay)
// load the same React bundle. They must NOT run the onboarding /
// permissions flows — otherwise the welcome cinematic or PermissionsScreen
// paints on top of e.g. the sidebar more popover.
const SUB_WINDOW_HASH_PREFIXES = ['#/more-menu', '#/settings', '#/quick-chat', '#/permission-overlay', '#/simulator/'];

function detectSubWindow(): boolean {
    if (typeof window === 'undefined') return false;
    const hash = window.location.hash;
    return SUB_WINDOW_HASH_PREFIXES.some(prefix => hash.startsWith(prefix));
}

// The mobile app has no welcome cinematic — a native phone app drops you
// straight into the UI. body[data-platform] is set pre-paint by the iOS entry.
function isMobilePlatform(): boolean {
    return typeof document !== 'undefined' && document.body.dataset.platform === 'ios';
}

// Local mirror of `onboarding.dismissed`. Written the first time we observe
// a returning-user state from the API; once set, we never replay the
// cinematic even if a subsequent /api/settings request fails or transiently
// returns defaults. Without this, a slow API on launch made the app look
// like a fresh install (onboarding plays, sidebar opacity stuck at 0).
const HAS_LAUNCHED_KEY = 'alma.hasLaunchedBefore';

function readHasLaunchedBefore(): boolean {
    try {
        return typeof window !== 'undefined' && window.localStorage?.getItem(HAS_LAUNCHED_KEY) === 'true';
    } catch {
        return false;
    }
}

function markHasLaunchedBefore(): void {
    try {
        window.localStorage?.setItem(HAS_LAUNCHED_KEY, 'true');
    } catch {
        /* localStorage can be unavailable in some sandboxed contexts */
    }
}

function AppContent() {
    const [isSubWindow] = useState(detectSubWindow);
    const [isLoading, setIsLoading] = useState(!isSubWindow);
    const [isMainVisible, setIsMainVisible] = useState(isSubWindow);
    const [isOnboardingVisible, setIsOnboardingVisible] = useState(false);
    // Wire the Appshot hotkey-fired stream into jotai state so the active
    // chat composer can pick it up. Sub-windows (Settings, Gallery, etc.)
    // don't receive these IPCs so the hook stays a no-op there.
    useAppshotShortcut();
    // Separate gate from the cinematic intro so existing users (who have
    // already dismissed `onboarding.dismissed`) still see the Permissions
    // step the first time they launch a build that ships it.
    const [isPermissionsVisible, setIsPermissionsVisible] = useState(false);
    const { startReveal, hideAllImmediately } = useReveal();

    useEffect(() => {
        if (isSubWindow) return;
        // Mobile: no welcome cinematic, no Permissions gate — go straight in.
        if (isMobilePlatform()) {
            markHasLaunchedBefore();
            setIsMainVisible(true);
            setIsOnboardingVisible(false);
            setIsPermissionsVisible(false);
            startReveal(true);
            setIsLoading(false);
            return;
        }
        // Load onboarding state from database
        const loadOnboardingState = async () => {
            const hasLaunchedBefore = readHasLaunchedBefore();
            try {
                const settings = await settingsApiService.loadSettings();
                const dismissed = (settings.onboarding?.dismissed ?? false) || hasLaunchedBefore;
                const permissionsDismissed = settings.onboarding?.permissionsDismissed ?? false;
                // The Permissions step only ships on macOS — the helpers
                // wired to it (AX, Screen Recording) don't exist elsewhere
                // and the screen would just say "no permissions required".
                const platform = await window.platform?.get?.().catch(() => null);
                const needsPermissionsStep = platform === 'darwin' && !permissionsDismissed;

                if (!dismissed) {
                    // First-ever launch: cinematic first, Permissions handled
                    // when that completes (handleOnboardingComplete).
                    setIsMainVisible(false);
                    setIsOnboardingVisible(true);
                    setIsPermissionsVisible(false);
                    hideAllImmediately();
                } else if (needsPermissionsStep) {
                    // Returning user, hasn't seen Permissions yet — show
                    // just that step, skip the cinematic.
                    setIsMainVisible(false);
                    setIsOnboardingVisible(false);
                    setIsPermissionsVisible(true);
                    hideAllImmediately();
                } else {
                    markHasLaunchedBefore();
                    setIsMainVisible(true);
                    setIsOnboardingVisible(false);
                    setIsPermissionsVisible(false);
                    startReveal(true);
                }
            } catch (error) {
                console.error('Failed to load onboarding state:', error);
                // Transient API failure: assume returning user when the local
                // flag is set, so we don't replay onboarding / leave the
                // sidebar stuck at opacity 0. Fresh installs (no flag) still
                // fall through to the main view here, matching prior
                // behavior — the next successful launch will set the flag.
                setIsMainVisible(true);
                setIsOnboardingVisible(false);
                setIsPermissionsVisible(false);
                startReveal(true);
            } finally {
                setIsLoading(false);
            }
        };

        loadOnboardingState();
    }, [hideAllImmediately, startReveal, isSubWindow]);

    const handleRevealMain = () => {
        setIsMainVisible(true);
    };

    const handleOnboardingComplete = useCallback(async () => {
        try {
            const settings = await settingsApiService.loadSettings();
            settings.onboarding = { ...settings.onboarding, dismissed: true };
            await settingsApiService.saveSettings(settings);
        } catch (error) {
            console.error('Failed to save onboarding state:', error);
        }

        setIsOnboardingVisible(false);

        // After the cinematic, if we're on macOS and Permissions hasn't
        // been dismissed yet, hand off to the PermissionsScreen instead of
        // revealing main directly.
        const platform = await window.platform?.get?.().catch(() => null);
        let needsPermissionsStep = false;
        try {
            const settings = await settingsApiService.loadSettings();
            needsPermissionsStep = platform === 'darwin' && !(settings.onboarding?.permissionsDismissed ?? false);
        } catch {
            /* fall through to direct reveal */
        }

        if (needsPermissionsStep) {
            setIsPermissionsVisible(true);
            return;
        }

        markHasLaunchedBefore();
        setIsMainVisible(true);
        startReveal();
    }, [startReveal]);

    const handlePermissionsComplete = useCallback(async () => {
        try {
            const settings = await settingsApiService.loadSettings();
            settings.onboarding = { ...settings.onboarding, dismissed: true, permissionsDismissed: true };
            await settingsApiService.saveSettings(settings);
        } catch (error) {
            console.error('Failed to save permissions onboarding state:', error);
        }
        markHasLaunchedBefore();
        setIsPermissionsVisible(false);
        setIsMainVisible(true);
        startReveal();
    }, [startReveal]);

    useEffect(() => {
        if (typeof window === 'undefined' || isSubWindow) {
            return;
        }

        let spacePressCount = 0;
        let resetTimer: number | undefined;

        const resetSequence = () => {
            spacePressCount = 0;
            if (resetTimer) {
                window.clearTimeout(resetTimer);
                resetTimer = undefined;
            }
        };

        const handleKeyDown = (event: KeyboardEvent) => {
            if (isOnboardingVisible || isPermissionsVisible || event.repeat) {
                resetSequence();
                return;
            }

            const target = event.target as HTMLElement | null;
            if (target) {
                const tagName = target.tagName?.toLowerCase();
                if (tagName === 'input' || tagName === 'textarea' || target.isContentEditable) {
                    resetSequence();
                    return;
                }
            }

            const isSpace = event.code === 'Space' || event.key === ' ';
            if (isSpace) {
                spacePressCount += 1;

                if (spacePressCount >= 7) {
                    resetSequence();
                    hideAllImmediately();
                    setIsOnboardingVisible(true);
                    setIsMainVisible(false);
                    return;
                }

                if (resetTimer) {
                    window.clearTimeout(resetTimer);
                }
                resetTimer = window.setTimeout(() => {
                    resetSequence();
                }, 1500);
            } else if (!event.metaKey && !event.ctrlKey && !event.altKey) {
                resetSequence();
            }
        };

        window.addEventListener('keydown', handleKeyDown);

        return () => {
            window.removeEventListener('keydown', handleKeyDown);
            if (resetTimer) {
                window.clearTimeout(resetTimer);
            }
        };
    }, [isOnboardingVisible, isPermissionsVisible, hideAllImmediately, isSubWindow]);

    if (isLoading) {
        return <div className="h-screen bg-background" />;
    }

    return (
        <div className="relative h-screen">
            <HashRouter>
                <PostHogPageView />
                <div className={cn('h-full transition-opacity duration-700 ease-in-out', isMainVisible ? 'opacity-100' : 'pointer-events-none opacity-0')}>
                    <MainLayoutWithSidebar />
                </div>

                {/* Global modals - must be inside HashRouter for navigation to work */}
                <PromptAppsModals />
                {!isSubWindow && <TeamNavHost />}
                {!isSubWindow && <NavigationHistoryRecorder />}
                {/* 「加入参考」expiry reminders: inside the router so the toast's
                    "keep as @" knows the current conversation. */}
                {!isSubWindow && <ScratchExpiryToasts />}
                {/* These two used to be permanent rows at the top of every sidebar.
                    They are dialogs now, opened from the "..." menu and the command
                    palette, so the thread list starts right under the titlebar. */}
                {!isSubWindow && <TimeCluesDialog />}
                {!isSubWindow && <ScratchReferencesDialog />}
            </HashRouter>

            {!isSubWindow && isOnboardingVisible && <OnboardingOverlay onBeginReveal={handleRevealMain} onComplete={handleOnboardingComplete} />}

            {!isSubWindow && isPermissionsVisible && (
                <div className="absolute inset-0 z-40 flex animate-in fade-in duration-300 motion-reduce:animate-none flex-col bg-background px-8 py-10">
                    <PermissionsScreen onContinue={handlePermissionsComplete} />
                </div>
            )}

            {!isSubWindow && <TtsDownloadNotifications />}

            {/* Window Capture: main window only — the more-menu action and the
                headless HTTP/CLI bridge both target this window's pixels. */}
            {!isSubWindow && <WindowCaptureHost />}
        </div>
    );
}

/**
 * More-menu "Team" → the team channel page, and `alma://` deep links from the
 * OS (main window only). `alma://team/join?link=<invite>` lands on the Team
 * page with the invite filled in — what the browser landing page opens.
 */
function TeamNavHost() {
    const navigate = useNavigate();
    useEffect(() => {
        if (!window.moreMenu?.onAction) return;
        return window.moreMenu.onAction(({ action }) => {
            if (action === 'open-team') navigate('/team');
        });
    }, [navigate]);
    useEffect(() => {
        const bridge = window.almaDeepLink;
        if (!bridge) return;
        const open = (raw: string) => {
            let url: URL;
            try {
                url = new URL(raw);
            } catch {
                return;
            }
            if (url.protocol !== 'alma:') return;
            const route = `${url.host}${url.pathname}`.replace(/\/+$/, '');
            if (route === 'team/join') {
                const link = url.searchParams.get('link') ?? '';
                navigate('/team', { state: { joinLink: link, nonce: Date.now() } });
            } else if (route === 'team') {
                navigate('/team');
            }
        };
        void bridge.pending().then(url => {
            if (url) open(url);
        });
        return bridge.onOpen(open);
    }, [navigate]);
    return null;
}

function AppWithProviders() {
    // Initial revealed state is false; AppContent will update it after loading settings from DB
    return (
        <PlatformProvider>
            <SWRConfig value={swrConfig}>
                <ThemeProvider>
                    <TooltipProvider delayDuration={300}>
                        <RevealProvider initialRevealed={false}>
                            <PromptAppsProvider>
                                <SidebarProvider>
                                    <ArtifactPanelProvider>
                                        <ArtifactWorkspaceProvider>
                                            <ChristmasProvider>
                                                <ConditionalPostHogProvider>
                                                    <ThreadGenerationCacheSync />
                                                    <AppContent />
                                                    <Toaster position="top-center" theme="system" />
                                                    <RemoteLaunchNotice />
                                                    <PluginInputBoxModal />
                                                    <PluginQuickPickModal />
                                                    <PluginConfirmModal />
                                                    <PluginNotificationListener />
                                                </ConditionalPostHogProvider>
                                            </ChristmasProvider>
                                        </ArtifactWorkspaceProvider>
                                    </ArtifactPanelProvider>
                                </SidebarProvider>
                            </PromptAppsProvider>
                        </RevealProvider>
                    </TooltipProvider>
                </ThemeProvider>
            </SWRConfig>
        </PlatformProvider>
    );
}

export function App() {
    return <AppWithProviders />;
}
