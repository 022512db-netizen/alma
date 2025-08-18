import { ipcRenderer, contextBridge } from 'electron';

// --------- Expose some API to the Renderer process ---------
contextBridge.exposeInMainWorld('ipcRenderer', {
    on(...args: Parameters<typeof ipcRenderer.on>) {
        const [channel, listener] = args;
        return ipcRenderer.on(channel, (event, ...args) => listener(event, ...args));
    },
    off(...args: Parameters<typeof ipcRenderer.off>) {
        const [channel, ...omit] = args;
        return ipcRenderer.off(channel, ...omit);
    },
    send(...args: Parameters<typeof ipcRenderer.send>) {
        const [channel, ...omit] = args;
        return ipcRenderer.send(channel, ...omit);
    },
    invoke(...args: Parameters<typeof ipcRenderer.invoke>) {
        const [channel, ...omit] = args;
        return ipcRenderer.invoke(channel, ...omit);
    },

    // You can expose other APTs you need here.
    // ...
});

// Expose window control APIs
contextBridge.exposeInMainWorld('windowControls', {
    minimize: () => ipcRenderer.invoke('window-minimize'),
    maximize: () => ipcRenderer.invoke('window-maximize'),
    close: () => ipcRenderer.invoke('window-close'),
    isMaximized: () => ipcRenderer.invoke('window-is-maximized'),
    isFocused: () => ipcRenderer.invoke('window-is-focused'),
    onFocusChange: (callback: (focused: boolean) => void) => {
        ipcRenderer.on('window-focus-changed', (_, focused) => callback(focused));
        return () => ipcRenderer.removeAllListeners('window-focus-changed');
    },
});

// Expose platform information API
contextBridge.exposeInMainWorld('platform', {
    get: () => ipcRenderer.invoke('platform-get'),
});

// Expose API server information API
contextBridge.exposeInMainWorld('apiServer', {
    getInfo: () => ipcRenderer.invoke('api-server-info'),
});

// Expose settings window API
contextBridge.exposeInMainWorld('settingsWindow', {
    open: (initialTab?: string) => ipcRenderer.invoke('settings-window-open', initialTab),
    close: () => ipcRenderer.invoke('settings-window-close'),
    onTabChange: (callback: (tab: string) => void) => {
        ipcRenderer.on('settings-change-tab', (_, tab) => callback(tab));
        return () => ipcRenderer.removeAllListeners('settings-change-tab');
    },
});
