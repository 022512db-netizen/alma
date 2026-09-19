// Phone ↔ backend connection state, as one tiny external store.
//
// The iOS shell decides how the renderer reaches its backend (on-device
// local mode, a direct URL on the LAN, or the end-to-end-encrypted relay to a
// desktop Alma) and owns the transport. The renderer only needs to know
// "where am I connected and is it healthy" so the phone drawer can show a
// truthful status row and offer reconnect. The shell writes here; the
// renderer subscribes with `usePhoneConnection()`.

import { useSyncExternalStore } from 'react';

export type PhoneConnectionKind = 'local' | 'direct' | 'relay';
export type PhoneConnectionStatus = 'online' | 'connecting' | 'offline' | 'error';

export interface PhoneConnectionState {
    kind: PhoneConnectionKind;
    status: PhoneConnectionStatus;
    /** Human label for the peer: relay host, LAN host, or empty for local. */
    peer: string;
    /** Last transport error, when status is 'error'. */
    error?: string;
    /** Wall-clock ms of the last transition into 'online'. */
    onlineSince?: number;
}

type Listener = () => void;

const DEFAULT_STATE: PhoneConnectionState = { kind: 'local', status: 'online', peer: '' };

let state: PhoneConnectionState = DEFAULT_STATE;
const listeners = new Set<Listener>();
let reconnectHandler: (() => void) | null = null;

export function getPhoneConnectionState(): PhoneConnectionState {
    return state;
}

export function setPhoneConnectionState(next: Partial<PhoneConnectionState>): void {
    const merged: PhoneConnectionState = { ...state, ...next };
    if (merged.status === 'online' && state.status !== 'online') merged.onlineSince = Date.now();
    if (merged.status !== 'error') delete merged.error;
    if (
        merged.kind === state.kind &&
        merged.status === state.status &&
        merged.peer === state.peer &&
        merged.error === state.error &&
        merged.onlineSince === state.onlineSince
    ) {
        return;
    }
    state = merged;
    for (const l of listeners) l();
}

export function subscribePhoneConnection(listener: Listener): () => void {
    listeners.add(listener);
    return () => {
        listeners.delete(listener);
    };
}

/** The shell registers how to force a fresh transport; the UI calls it. */
export function registerPhoneReconnect(handler: (() => void) | null): void {
    reconnectHandler = handler;
}

export function requestPhoneReconnect(): void {
    reconnectHandler?.();
}

export function usePhoneConnection(): PhoneConnectionState {
    return useSyncExternalStore(subscribePhoneConnection, getPhoneConnectionState, getPhoneConnectionState);
}
