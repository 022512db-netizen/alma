import React, { useEffect } from 'react';
import ReactDOM from 'react-dom/client';
import { SWRConfig } from 'swr';
import { usePostHog } from 'posthog-js/react';
import { Toaster } from 'sonner';
import '@/index.css';
import '@/lib/i18n';
import '@/lib/clipboard-polyfill'; // Must be imported early to override navigator.clipboard
import { initObservability, PostHogProvider, isPostHogConfigured, getPostHogConfig } from '@/lib/observability';
import { LiveCodingWindow } from '@/pages/LiveCodingWindow';
import { ThemeProvider } from '@/contexts/ThemeContext';
import { PlatformProvider } from '@/contexts/PlatformContext';
import { swrConfig } from '@/lib/swr-config';
import { useTheme } from '@/hooks/useTheme';

// Initialize observability (Sentry)
initObservability();

// Track live coding window pageview
// eslint-disable-next-line react-refresh/only-export-components
function LiveCodingPageView() {
    const posthog = usePostHog();

    useEffect(() => {
        if (posthog) {
            posthog.capture('$pageview', {
                $current_url: '/livecoding',
            });
        }
    }, [posthog]);

    return null;
}

// eslint-disable-next-line react-refresh/only-export-components
function ThemedToaster() {
    const { effectiveTheme } = useTheme();
    return <Toaster position="top-center" theme={effectiveTheme} />;
}

// eslint-disable-next-line react-refresh/only-export-components
function LiveCodingApp() {
    return (
        <PlatformProvider>
            <SWRConfig value={swrConfig}>
                <ThemeProvider>
                    <LiveCodingPageView />
                    <LiveCodingWindow />
                    <ThemedToaster />
                </ThemeProvider>
            </SWRConfig>
        </PlatformProvider>
    );
}

// eslint-disable-next-line react-refresh/only-export-components
function Root() {
    if (isPostHogConfigured()) {
        const { apiKey, options } = getPostHogConfig();
        return (
            <PostHogProvider apiKey={apiKey} options={options}>
                <LiveCodingApp />
            </PostHogProvider>
        );
    }

    return <LiveCodingApp />;
}

ReactDOM.createRoot(document.getElementById('root')!).render(
    <React.StrictMode>
        <Root />
    </React.StrictMode>
);

// Use contextBridge
window.ipcRenderer?.on('main-process-message', (_event, message) => {
    console.log(message);
});

// Handle code received from main window
window.ipcRenderer?.on('livecoding-code', (_event, code: string) => {
    // Dispatch custom event for the LiveCodingWindow to handle
    window.dispatchEvent(new CustomEvent('livecoding-code-received', { detail: code }));
});
