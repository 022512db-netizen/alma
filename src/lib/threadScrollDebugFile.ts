export const THREAD_SCROLL_DEBUG_TARGET_THREAD_ID = 'moy3m0zbyeygluizg67';
export const THREAD_SCROLL_DEBUG_LOG_PATH = '/tmp/alma-thread-scroll-debug.log';

type ThreadScrollDebugPayload = Record<string, unknown>;

const writeThreadScrollDebugLog = (op: 'append' | 'clear', entry?: ThreadScrollDebugPayload) => {
    if (typeof window === 'undefined' || !window.ipcRenderer?.invoke) return;
    void window.ipcRenderer.invoke('thread-scroll-debug-log', { op, entry }).catch(() => {
        // Diagnostic-only logging must never affect chat rendering.
    });
};

export const isTargetThreadScrollDebug = (threadId?: string | null) => threadId === THREAD_SCROLL_DEBUG_TARGET_THREAD_ID;

export const clearTargetThreadScrollDebugLog = (threadId?: string | null, reason?: string) => {
    if (!isTargetThreadScrollDebug(threadId)) return;
    writeThreadScrollDebugLog('clear', {
        event: 'log-cleared',
        reason,
        threadId,
    });
};

export const logTargetThreadScrollDebug = (threadId: string | undefined | null, event: string, data: ThreadScrollDebugPayload = {}) => {
    if (!isTargetThreadScrollDebug(threadId)) return;
    writeThreadScrollDebugLog('append', {
        event,
        threadId,
        t: typeof performance !== 'undefined' ? Math.round(performance.now()) : null,
        url: typeof window !== 'undefined' ? window.location.href : null,
        ...data,
    });
};
