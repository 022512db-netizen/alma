import React from 'react';
import ReactDOM from 'react-dom/client';
import { SWRConfig } from 'swr';
import { Toaster } from 'sonner';
import '@/index.css';
import '@/lib/i18n';
import '@/lib/clipboard-polyfill'; // Must be imported early to override navigator.clipboard
import { initObservability } from '@/lib/observability';
import { ShareWindow } from '@/pages/ShareWindow';
import { ThemeProvider } from '@/contexts/ThemeContext';
import { PlatformProvider } from '@/contexts/PlatformContext';
import { swrConfig } from '@/lib/swr-config';
import { useTheme } from '@/hooks/useTheme';

// Initialize observability (Sentry)
initObservability();

// eslint-disable-next-line react-refresh/only-export-components
function ThemedToaster() {
    const { effectiveTheme } = useTheme();
    return <Toaster position="top-center" theme={effectiveTheme} />;
}

// eslint-disable-next-line react-refresh/only-export-components
function ShareApp() {
    return (
        <PlatformProvider>
            <SWRConfig value={swrConfig}>
                <ThemeProvider>
                    <ShareWindow />
                    <ThemedToaster />
                </ThemeProvider>
            </SWRConfig>
        </PlatformProvider>
    );
}

ReactDOM.createRoot(document.getElementById('root')!).render(
    <React.StrictMode>
        <ShareApp />
    </React.StrictMode>
);

// Use contextBridge
window.ipcRenderer?.on('main-process-message', (_event, message) => {
    console.log(message);
});
