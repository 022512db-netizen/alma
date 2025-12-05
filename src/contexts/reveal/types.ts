export interface RevealState {
    sidebarVisible: boolean;
    buttonsVisible: boolean;
    contentVisible: boolean;
    messagesVisible: boolean;
    inputVisible: boolean;
    isRevealing: boolean;
    fadeDuration: number;
    immediate: boolean; // When true, transitions should be instant (0ms)
}

export interface RevealContextValue extends RevealState {
    startReveal: (fast?: boolean) => void;
    skipReveal: () => void;
    hideAllImmediately: () => void;
}
