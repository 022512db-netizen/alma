import React, { useEffect } from 'react';
import ReactDOM from 'react-dom/client';
import { SWRConfig } from 'swr';
import { usePostHog } from 'posthog-js/react';
import { Toaster } from 'sonner';
import '@/index.css';
import '@/lib/i18n';
import '@/lib/clipboard-polyfill'; // Must be imported early to override navigator.clipboard
import { initObservability } from '@/lib/observability';
import { ConditionalPostHogProvider } from '@/components/ConditionalPostHogProvider';
import { SettingsWindow } from '@/pages/SettingsWindow';
import { PluginInputBoxModal } from '@/components/PluginInputBoxModal';
import { PluginQuickPickModal } from '@/components/PluginQuickPickModal';
import { PluginConfirmModal } from '@/components/PluginConfirmModal';
import { PluginNotificationListener } from '@/components/PluginNotificationListener';
import { ThemeProvider } from '@/contexts/ThemeContext';
import { PlatformProvider } from '@/contexts/PlatformContext';
import { swrConfig } from '@/lib/swr-config';
import { useTheme } from '@/hooks/useTheme';

// Initialize observability (Sentry)
initObservability();

// Track settings window pageview
// eslint-disable-next-line react-refresh/only-export-components
function SettingsPageView() {
    const posthog = usePostHog();

    useEffect(() => {
        if (posthog) {
            posthog.capture('$pageview', {
                $current_url: '/settings',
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
function SettingsApp() {
    return (
        <PlatformProvider>
            <SWRConfig value={swrConfig}>
                <ConditionalPostHogProvider>
                    <ThemeProvider>
                        <SettingsPageView />
                        <SettingsWindow />
                        <ThemedToaster />
                        <PluginInputBoxModal />
                        <PluginQuickPickModal />
                        <PluginConfirmModal />
                        <PluginNotificationListener />
                    </ThemeProvider>
                </ConditionalPostHogProvider>
            </SWRConfig>
        </PlatformProvider>
    );
}

// eslint-disable-next-line react-refresh/only-export-components
function Root() {
    return <SettingsApp />;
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
