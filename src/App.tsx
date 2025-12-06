import { useEffect, useState } from 'react';
import { HashRouter, Routes, Route } from 'react-router-dom';
import { SWRConfig } from 'swr';
import '@/App.css';
import { Main } from '@/pages/Main';
import { Chat } from '@/pages/Chat';
import { SettingsWindow } from '@/pages/SettingsWindow';
import { QuickChat } from '@/pages/QuickChat';
import { Layout } from '@/components/Layout';
import { ChatLayout } from '@/components/ChatLayout';
import { PostHogPageView } from '@/components/PostHogPageView';
import { ThemeProvider } from '@/contexts/ThemeContext';
import { RevealProvider } from '@/contexts/RevealContext';
import { useReveal } from '@/contexts/useRevealContext';
import { swrConfig } from '@/lib/swr-config';
import { cn } from '@/lib/utils';
import { OnboardingOverlay } from '@/components/OnboardingOverlay';
import { PostHogProvider, isPostHogConfigured, getPostHogConfig } from '@/lib/observability';

const ONBOARDING_DISMISSED_KEY = 'alma:onboarding-dismissed';

const getOnboardingDismissed = () => {
    if (typeof window === 'undefined') {
        return true;
    }

    return window.localStorage.getItem(ONBOARDING_DISMISSED_KEY) === 'true';
};

function AppContent() {
    const [isMainVisible, setIsMainVisible] = useState<boolean>(() => getOnboardingDismissed());
    const [isOnboardingVisible, setIsOnboardingVisible] = useState<boolean>(() => !getOnboardingDismissed());
    const { startReveal, hideAllImmediately } = useReveal();

    useEffect(() => {
        // Sync initial state when running in environments where window is defined late.
        const dismissed = getOnboardingDismissed();
        setIsMainVisible(dismissed);
        setIsOnboardingVisible(!dismissed);
        if (!dismissed) {
            hideAllImmediately();
        }
    }, [hideAllImmediately]);

    const handleRevealMain = () => {
        setIsMainVisible(true);
    };

    const handleOnboardingComplete = () => {
        if (typeof window !== 'undefined') {
            window.localStorage.setItem(ONBOARDING_DISMISSED_KEY, 'true');
        }

        setIsOnboardingVisible(false);
        setIsMainVisible(true);
        // Start reveal animation after onboarding has completely faded out
        startReveal();
    };

    useEffect(() => {
        if (typeof window === 'undefined') {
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
            if (isOnboardingVisible || event.repeat) {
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
    }, [isOnboardingVisible, hideAllImmediately]);

    return (
        <div className="relative h-screen">
            <HashRouter>
                <PostHogPageView />
                <div className={cn('h-full transition-opacity duration-700 ease-in-out', isMainVisible ? 'opacity-100' : 'pointer-events-none opacity-0')}>
                    <Routes>
                        <Route path="/settings" element={<SettingsWindow />} />
                        <Route path="/quick-chat" element={<QuickChat />} />
                        <Route
                            path="*"
                            element={
                                <Routes>
                                    <Route
                                        path="/"
                                        element={
                                            <Layout>
                                                <Main />
                                            </Layout>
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
                </div>
            </HashRouter>

            {isOnboardingVisible && <OnboardingOverlay onBeginReveal={handleRevealMain} onComplete={handleOnboardingComplete} />}
        </div>
    );
}

function AppWithProviders() {
    const initialRevealed = getOnboardingDismissed();

    return (
        <SWRConfig value={swrConfig}>
            <ThemeProvider>
                <RevealProvider initialRevealed={initialRevealed}>
                    <AppContent />
                </RevealProvider>
            </ThemeProvider>
        </SWRConfig>
    );
}

export function App() {
    // Wrap with PostHogProvider only if configured
    if (isPostHogConfigured()) {
        const { apiKey, options } = getPostHogConfig();
        return (
            <PostHogProvider apiKey={apiKey} options={options}>
                <AppWithProviders />
            </PostHogProvider>
        );
    }

    return <AppWithProviders />;
}
