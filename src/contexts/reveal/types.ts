export interface RevealState {
    sidebarVisible: boolean;
    buttonsVisible: boolean;
    contentVisible: boolean;
    messagesVisible: boolean;
    inputVisible: boolean;
    isRevealing: boolean;
    fadeDuration: number;
    immediate: boolean; // When true, transitions should be instant (0ms)
    // Bumped on every startReveal so the reveal-timer effect re-arms its
    // one-shot timers even when isRevealing is already true. Without this a
    // second startReveal (e.g. from an AppContent remount) would reset the
    // visibility flags without rescheduling the timers, leaving the sidebar
    // stuck at opacity-0 while later steps (buttons) still fire.
    revealNonce: number;
}

export interface RevealContextValue extends RevealState {
    startReveal: (fast?: boolean) => void;
    skipReveal: () => void;
    hideAllImmediately: () => void;
}
