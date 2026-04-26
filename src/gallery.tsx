import React from 'react';
import ReactDOM from 'react-dom/client';
import { SWRConfig } from 'swr';
import '@/index.css';
import '@/lib/i18n';
import '@/lib/clipboard-polyfill'; // Must be imported early to override navigator.clipboard
import { initObservability } from '@/lib/observability';
import { ConditionalPostHogProvider } from '@/components/ConditionalPostHogProvider';
import { GalleryWindow } from '@/pages/GalleryWindow';
import { ThemeProvider } from '@/contexts/ThemeContext';
import { PlatformProvider } from '@/contexts/PlatformContext';
import { swrConfig } from '@/lib/swr-config';

// Initialize observability (Sentry)
initObservability();

// eslint-disable-next-line react-refresh/only-export-components
function GalleryApp() {
    return (
        <PlatformProvider>
            <SWRConfig value={swrConfig}>
                <ConditionalPostHogProvider>
                    <ThemeProvider>
                        <GalleryWindow />
                    </ThemeProvider>
                </ConditionalPostHogProvider>
            </SWRConfig>
        </PlatformProvider>
    );
}

// eslint-disable-next-line react-refresh/only-export-components
function Root() {
    return <GalleryApp />;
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
