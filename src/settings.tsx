import React from 'react';
import ReactDOM from 'react-dom/client';
import { SWRConfig } from 'swr';
import '@/index.css';
import '@/lib/i18n';
import { SettingsWindow } from '@/pages/SettingsWindow';
import { ThemeProvider } from '@/contexts/ThemeContext';
import { swrConfig } from '@/lib/swr-config';

ReactDOM.createRoot(document.getElementById('root')!).render(
    <React.StrictMode>
        <SWRConfig value={swrConfig}>
            <ThemeProvider>
                <SettingsWindow />
            </ThemeProvider>
        </SWRConfig>
    </React.StrictMode>
);

// Use contextBridge
window.ipcRenderer.on('main-process-message', (_event, message) => {
    console.log(message);
});
