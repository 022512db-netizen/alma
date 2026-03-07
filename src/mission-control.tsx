import React from 'react';
import ReactDOM from 'react-dom/client';
import { SWRConfig } from 'swr';
import '@/index.css';
import '@/lib/i18n';
import '@/lib/clipboard-polyfill';
import { initObservability, PostHogProvider, isPostHogConfigured, getPostHogConfig } from '@/lib/observability';
import { MissionControlWindow } from '@/pages/MissionControlWindow';
import { ThemeProvider } from '@/contexts/ThemeContext';
import { PlatformProvider } from '@/contexts/PlatformContext';
import { swrConfig } from '@/lib/swr-config';

initObservability();

// eslint-disable-next-line react-refresh/only-export-components
function MissionControlApp() {
    return (
        <PlatformProvider>
            <SWRConfig value={swrConfig}>
                <ThemeProvider>
                    <MissionControlWindow />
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
                <MissionControlApp />
            </PostHogProvider>
        );
    }

    return <MissionControlApp />;
}

ReactDOM.createRoot(document.getElementById('root')!).render(
    <React.StrictMode>
        <Root />
    </React.StrictMode>
);

window.ipcRenderer?.on('main-process-message', (_event, message) => {
    console.log(message);
});
