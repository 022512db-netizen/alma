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
}
