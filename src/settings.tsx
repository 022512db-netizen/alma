import React from 'react';
import ReactDOM from 'react-dom/client';
import '@/index.css';
import '@/lib/i18n';
import { SettingsWindow } from '@/pages/SettingsWindow';

ReactDOM.createRoot(document.getElementById('root')!).render(
    <React.StrictMode>
        <SettingsWindow />
    </React.StrictMode>
);

// Use contextBridge
window.ipcRenderer.on('main-process-message', (_event, message) => {
    console.log(message);
});
