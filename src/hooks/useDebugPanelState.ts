import { useSyncExternalStore } from 'react';

export type DebugTab = 'stream' | 'scroll' | 'sse';

interface DebugPanelState {
    visible: boolean;
    activeTab: DebugTab;
}

let _state: DebugPanelState = { visible: false, activeTab: 'stream' };
const _listeners = new Set<() => void>();

function notify() {
    _listeners.forEach(fn => fn());
}

export function setDebugPanelVisible(v: boolean) {
    _state = { ..._state, visible: v };
    notify();
}

export function setDebugPanelTab(tab: DebugTab) {
    _state = { ..._state, activeTab: tab };
    notify();
}

export function toggleDebugPanel() {
    _state = { ..._state, visible: !_state.visible };
    notify();
}

export function getDebugPanelState(): DebugPanelState {
    return _state;
}

function subscribe(listener: () => void) {
    _listeners.add(listener);
    return () => _listeners.delete(listener);
}

function getSnapshot() {
    return _state;
}

/** Hook to read the debug panel state */
export function useDebugPanelState(): DebugPanelState {
    return useSyncExternalStore(subscribe, getSnapshot, getSnapshot);
}
