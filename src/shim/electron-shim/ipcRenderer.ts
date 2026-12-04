// ipcRenderer shim — a tiny EventEmitter that satisfies the subset of
// Electron's IpcRenderer surface that the renderer actually uses
// (`on / off / removeListener / removeAllListeners / send / invoke / postMessage`).
//
// On desktop, IPC events are fired by the main process (e.g. 'navigate-to-thread',
// 'window-focus-changed', 'main-process-message'). On iOS we keep the API
// available so subscribers don't crash; events the iOS app cares about
// (push notifications, deep links) are bridged into this emitter by the
// iOS runtime layer (see ios-runtime.ts).

type Listener = (event: unknown, ...args: unknown[]) => void;

class IpcEmitter {
    private listeners = new Map<string, Set<Listener>>();

    on(channel: string, listener: Listener) {
        let set = this.listeners.get(channel);
        if (!set) {
            set = new Set();
            this.listeners.set(channel, set);
        }
        set.add(listener);
        return this;
    }

    off(channel: string, listener: Listener) {
        this.listeners.get(channel)?.delete(listener);
        return this;
    }

    removeListener(channel: string, listener: Listener) {
        return this.off(channel, listener);
    }

    removeAllListeners(channel?: string) {
        if (channel) this.listeners.delete(channel);
        else this.listeners.clear();
        return this;
    }

    emit(channel: string, ...args: unknown[]) {
        const set = this.listeners.get(channel);
        if (!set) return false;
        const event = {};
        for (const fn of set) {
            try {
                fn(event, ...args);
            } catch (err) {
                console.error(`[ios-ipc] listener error for ${channel}:`, err);
            }
        }
        return true;
    }

    // The renderer occasionally calls `send` / `invoke` for fire-and-forget IPC.
    // We log them so we can audit which features try to talk to a missing main process.
    send(channel: string, ...args: unknown[]) {
        if (import.meta.env.DEV) console.debug('[ios-ipc] ignored send →', channel, args);
    }

    invoke(channel: string, ..._args: unknown[]): Promise<unknown> {
        if (import.meta.env.DEV) console.debug('[ios-ipc] ignored invoke →', channel);
        return Promise.resolve(undefined);
    }

    postMessage(_channel: string, _message: unknown, _transfer?: MessagePort[]) {
        /* noop */
    }

    sendToHost(_channel: string, ..._args: unknown[]) {
        /* noop */
    }
}

export const ipcRendererShim = new IpcEmitter();

// Allow the iOS runtime to publish events into the renderer's IPC stream.
export function emitIPC(channel: string, ...args: unknown[]) {
    ipcRendererShim.emit(channel, ...args);
}
