import React from 'react';
import ReactDOM from 'react-dom/client';
import { SWRConfig } from 'swr';
import '@/index.css';
import '@/lib/i18n';
import '@/lib/clipboard-polyfill'; // Must be imported early to override navigator.clipboard
import { initObservability, PostHogProvider, isPostHogConfigured, getPostHogConfig } from '@/lib/observability';
import { LightboxWindow } from '@/pages/LightboxWindow';
import { ThemeProvider } from '@/contexts/ThemeContext';
import { PlatformProvider } from '@/contexts/PlatformContext';
import { swrConfig } from '@/lib/swr-config';

// Initialize observability (Sentry)
initObservability();

// eslint-disable-next-line react-refresh/only-export-components
function LightboxApp() {
    return (
        <PlatformProvider>
            <SWRConfig value={swrConfig}>
                <ThemeProvider>
                    <LightboxWindow />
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
                <LightboxApp />
            </PostHogProvider>
        );
    }

    return <LightboxApp />;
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
