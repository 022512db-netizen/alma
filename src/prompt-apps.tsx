import React, { useEffect } from 'react';
import ReactDOM from 'react-dom/client';
import { SWRConfig } from 'swr';
import { usePostHog } from 'posthog-js/react';
import '@/index.css';
import '@/lib/i18n';
import { initObservability, PostHogProvider, isPostHogConfigured, getPostHogConfig } from '@/lib/observability';
import { PromptAppsWindow } from '@/pages/PromptAppsWindow';
import { ThemeProvider } from '@/contexts/ThemeContext';
import { swrConfig } from '@/lib/swr-config';

// Initialize observability (Sentry)
initObservability();

// Track prompt apps window pageview
// eslint-disable-next-line react-refresh/only-export-components
function PromptAppsPageView() {
    const posthog = usePostHog();

    useEffect(() => {
        if (posthog) {
            posthog.capture('$pageview', {
                $current_url: '/prompt-apps',
            });
        }
    }, [posthog]);

    return null;
}

// eslint-disable-next-line react-refresh/only-export-components
function PromptAppsApp() {
    return (
        <SWRConfig value={swrConfig}>
            <ThemeProvider>
                <PromptAppsPageView />
                <PromptAppsWindow />
            </ThemeProvider>
        </SWRConfig>
    );
}

// eslint-disable-next-line react-refresh/only-export-components
function Root() {
    if (isPostHogConfigured()) {
        const { apiKey, options } = getPostHogConfig();
        return (
            <PostHogProvider apiKey={apiKey} options={options}>
                <PromptAppsApp />
            </PostHogProvider>
        );
    }

    return <PromptAppsApp />;
}

ReactDOM.createRoot(document.getElementById('root')!).render(
    <React.StrictMode>
        <Root />
    </React.StrictMode>
);

// Use contextBridge
window.ipcRenderer.on('main-process-message', (_event, message) => {
    console.log(message);
});
