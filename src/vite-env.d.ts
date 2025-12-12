/// <reference types="vite/client" />

declare module '*.ttf' {
    const src: string;
    export default src;
}

declare module '*.woff' {
    const src: string;
    export default src;
}

declare module '*.woff2' {
    const src: string;
    export default src;
}

interface Window {
    promptAppRunner?: {
        open: (promptApp: unknown) => Promise<string>;
        close: () => Promise<void>;
        getPromptApp: () => Promise<unknown>;
        navigateToThread: (threadId: string) => Promise<string>;
    };
    settingsWindow?: {
        open: (initialTab?: string) => Promise<string>;
        close: () => Promise<void>;
        getInitialTab: () => Promise<string | null>;
        onTabChange: (callback: (tab: string) => void) => () => void;
        navigateToThread: (threadId: string) => Promise<string>;
    };
    selectDirectory?: () => Promise<string | null>;
}
