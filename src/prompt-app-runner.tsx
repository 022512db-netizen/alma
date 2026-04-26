import React, { useEffect } from 'react';
import ReactDOM from 'react-dom/client';
import { SWRConfig } from 'swr';
import { usePostHog } from 'posthog-js/react';
import '@/index.css';
import '@/lib/i18n';
import '@/lib/clipboard-polyfill'; // Must be imported early to override navigator.clipboard
import { initObservability } from '@/lib/observability';
import { ConditionalPostHogProvider } from '@/components/ConditionalPostHogProvider';
import { PromptAppRunnerWindow } from '@/pages/PromptAppRunnerWindow';
import { ThemeProvider } from '@/contexts/ThemeContext';
import { swrConfig } from '@/lib/swr-config';

// Initialize observability (Sentry)
initObservability();

// Track prompt app runner window pageview
// eslint-disable-next-line react-refresh/only-export-components
function PromptAppRunnerPageView() {
    const posthog = usePostHog();

    useEffect(() => {
        if (posthog) {
            posthog.capture('$pageview', {
                $current_url: '/prompt-app-runner',
            });
        }
    }, [posthog]);

    return null;
}

// eslint-disable-next-line react-refresh/only-export-components
function PromptAppRunnerApp() {
    return (
        <SWRConfig value={swrConfig}>
            <ConditionalPostHogProvider>
                <ThemeProvider>
                    <PromptAppRunnerPageView />
                    <PromptAppRunnerWindow />
                </ThemeProvider>
            </ConditionalPostHogProvider>
        </SWRConfig>
    );
}

// eslint-disable-next-line react-refresh/only-export-components
function Root() {
    return <PromptAppRunnerApp />;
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
