/** Single-window equivalents of desktop navigation. No local-machine IPC. */
export function installConnectedWindowBridges() {
    let previousHash = '#/';
    let initialTab: string | null = null;
    window.settingsWindow = {
        open: async tab => {
            if (!window.location.hash.startsWith('#/settings')) previousHash = window.location.hash;
            initialTab = tab || null;
            window.location.hash = '#/settings';
            return 'connected-settings';
        },
        close: async () => {
            window.location.hash = previousHash;
        },
        navigateToThread: async threadId => {
            window.location.hash = `#/chat/${encodeURIComponent(threadId)}`;
            return 'connected-thread';
        },
        getInitialTab: async () => initialTab,
        onTabChange: () => () => {},
    };
    type Menu = typeof window.moreMenu;
    const show = new Set<Parameters<Menu['onShowInApp']>[0]>();
    const hide = new Set<Parameters<Menu['onHideInApp']>[0]>();
    const actions = new Set<Parameters<Menu['onAction']>[0]>();
    const states = new Set<Parameters<Menu['onState']>[0]>();
    let visible = false;
    let closeTimer: ReturnType<typeof setTimeout> | undefined;
    const cancel = async () => {
        clearTimeout(closeTimer);
    };
    const close = async () => {
        await cancel();
        visible = false;
        hide.forEach(listener => listener());
        states.forEach(listener => listener('closed'));
    };
    const subscribe = <T>(listeners: Set<T>, listener: T) => {
        listeners.add(listener);
        return () => {
            listeners.delete(listener);
        };
    };
    window.moreMenu = {
        open: async payload => {
            await cancel();
            if (visible) {
                await close();
                return 'connected-menu';
            }
            visible = true;
            show.forEach(listener => listener({ ...payload, showExternalThreads: !!payload.showExternalThreads }));
            states.forEach(listener => listener('open'));
            return 'connected-menu';
        },
        close,
        cancelClose: cancel,
        scheduleClose: async () => {
            await cancel();
            closeTimer = setTimeout(() => {
                void close();
            }, 250);
        },
        emit: async (action, payload) => {
            actions.forEach(listener => listener({ action, payload }));
        },
        reportSize: async () => {},
        prewarm: async () => {},
        onSetAnchor: () => () => {},
        onHide: listener => subscribe(hide, listener),
        onShowInApp: listener => subscribe(show, listener),
        onHideInApp: listener => subscribe(hide, listener),
        onAction: listener => subscribe(actions, listener),
        onState: listener => subscribe(states, listener),
    };
}
