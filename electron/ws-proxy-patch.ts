/**
 * Patches the `ws` WebSocket to support proxy connections.
 *
 * IMPORTANT: This module MUST be imported before discord.js or any library
 * that uses `ws` and captures `ws.WebSocket` at import time (e.g. @discordjs/ws).
 *
 * The patch replaces `ws.WebSocket` with a subclass that injects a proxy agent
 * (from the user's network settings) into every outbound WebSocket connection.
 * Local connections (localhost/127.0.0.1/::1) bypass the proxy.
 */
/* eslint-disable @typescript-eslint/no-explicit-any, @typescript-eslint/no-require-imports */
import { createRequire } from 'node:module';
import { getProxyNodeAgent } from './network';

// Use require() to get the mutable CJS exports object.
// ESM namespace objects (from `import * as ws`) are frozen/read-only.
const require_ = createRequire(import.meta.url);
const wsModule = require_('ws');
const OriginalWebSocket = wsModule.WebSocket;

function isLocalAddress(address: string | URL): boolean {
    try {
        const url = typeof address === 'string' ? new URL(address) : address;
        const host = url.hostname;
        return host === 'localhost' || host === '127.0.0.1' || host === '::1' || host === '0.0.0.0';
    } catch {
        return false;
    }
}

class ProxiedWebSocket extends OriginalWebSocket {
    constructor(address: string | URL, protocols?: string | string[], options?: any) {
        const agent = isLocalAddress(address) ? undefined : getProxyNodeAgent(String(address));
        if (agent) {
            super(address, protocols, { ...options, agent });
        } else {
            super(address, protocols, options);
        }
    }
}

// Copy static properties (CONNECTING, OPEN, CLOSING, CLOSED, etc.)
for (const key of Object.getOwnPropertyNames(OriginalWebSocket)) {
    if (key !== 'prototype' && key !== 'length' && key !== 'name') {
        try {
            const descriptor = Object.getOwnPropertyDescriptor(OriginalWebSocket, key);
            if (descriptor) {
                Object.defineProperty(ProxiedWebSocket, key, descriptor);
            }
        } catch {
            /* skip non-configurable properties */
        }
    }
}

// Replace ws.WebSocket so that any module importing `ws` after this point
// (or holding a reference to the ws module exports) gets the patched version.
// This works because @discordjs/ws does `var import_ws = require("ws")`
// and then `var WebSocketConstructor = import_ws.WebSocket`, capturing the
// value at that time. By patching before discord.js loads, WebSocketConstructor
// gets our ProxiedWebSocket.
wsModule.WebSocket = ProxiedWebSocket;
