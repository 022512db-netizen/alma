import { useSyncExternalStore } from 'react';
import { apiClient } from '@/services/apiClient';

export interface SSEDebugEntry {
    t: number;
    line: string;
    source: 'api' | 'injected' | 'delta';
    type?: string;
    summary?: string;
}

let _entries: SSEDebugEntry[] = [];
let _connected = false;
let _ws: WebSocket | null = null;
const _listeners = new Set<() => void>();

// Batch notifications — collapse rapid-fire events into a single React render
let _notifyScheduled = false;
function notify() {
    if (_notifyScheduled) return;
    _notifyScheduled = true;
    queueMicrotask(() => {
        _notifyScheduled = false;
        _snapshot = { entries: _entries, connected: _connected };
        for (const fn of _listeners) fn();
    });
}

function parseSSELine(line: string, source: 'api' | 'injected' | 'delta'): Omit<SSEDebugEntry, 't'> {
    const dataStr = line.startsWith('data: ') ? line.slice(6).trim() : line;
    if (dataStr === '[DONE]') {
        return { line, source, type: '[DONE]', summary: 'Stream ended' };
    }
    try {
        const data = JSON.parse(dataStr);

        // Delta tracker output — show type, partIndex, state
        if (source === 'delta') {
            const dtype: string = data.type || '?';
            let summary = `[${data.partIndex ?? '?'}]`;
            if (data.partType) summary += ` ${data.partType}`;
            if (data.state) summary += ` state=${data.state}`;
            if (data.text) summary += ` "${String(data.text).slice(0, 40)}"`;
            if (data.inputKey) summary += ` key=${data.inputKey}`;
            return { line, source, type: dtype, summary };
        }

        const type: string = data.type || data.object || '?';

        let summary = '';
        if (data.item_id) summary += `[…${data.item_id.slice(-8)}]`;
        if (data.item?.type) summary += ` item.type=${data.item.type}`;
        if (data.item?.id) summary += ` item.id=…${data.item.id.slice(-8)}`;

        if (data.object === 'chat.completion.chunk' && data.choices?.[0]?.delta) {
            const delta = data.choices[0].delta;
            const deltaKeys = Object.keys(delta).join(',');
            if (deltaKeys) summary += ` delta={${deltaKeys}}`;
            if (delta.content) summary += ` "${delta.content.slice(0, 30)}"`;
            if (delta.reasoning_content) summary += ` reasoning="${delta.reasoning_content.slice(0, 30)}"`;
        }

        if (data.delta) summary += ` "${String(data.delta).slice(0, 40)}"`;

        return { line, source, type, summary: summary.trim() };
    } catch {
        return { line, source, type: 'raw', summary: line.slice(0, 80) };
    }
}

export function clearSSELog() {
    _entries = [];
    _snapshot = { entries: _entries, connected: _connected };
    for (const fn of _listeners) fn();
}

export function connectSSEDebug() {
    if (_ws) return;
    // Derive from the api client so this also works when the backend is
    // remote (iOS app / mobile relay), where the base URL can carry a path
    // prefix like https://relay.host/c/<code>.
    const wsURL = apiClient.getWebSocketURL('/ws/debug-sse') ?? 'ws://localhost:23001/ws/debug-sse';
    const ws = new WebSocket(wsURL);
    _ws = ws;

    ws.onopen = () => {
        _connected = true;
        notify();
    };
    ws.onmessage = e => {
        try {
            const event = JSON.parse(e.data as string) as { line: string; source: 'api' | 'injected' | 'delta' };
            const parsed = parseSSELine(event.line, event.source);
            _entries.push({ t: Date.now(), ...parsed });
            notify();
        } catch {
            // ignore
        }
    };
    ws.onclose = () => {
        _connected = false;
        _ws = null;
        notify();
    };
    ws.onerror = () => {
        _connected = false;
        _ws = null;
        notify();
    };
}

export function disconnectSSEDebug() {
    if (_ws) {
        _ws.close();
        _ws = null;
        _connected = false;
        notify();
    }
}

function subscribe(listener: () => void) {
    _listeners.add(listener);
    return () => _listeners.delete(listener);
}

let _snapshot = { entries: _entries, connected: _connected };

export function useSSEDebugState() {
    return useSyncExternalStore(
        subscribe,
        () => _snapshot,
        () => _snapshot
    );
}
