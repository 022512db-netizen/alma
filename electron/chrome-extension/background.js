// Alma Browser Relay - Background Service Worker
// Connects Chrome to Alma via WebSocket for AI-powered browser control

let ws = null;
let reconnectDelay = 1000;
const MAX_RECONNECT_DELAY = 30000;
const KEEPALIVE_INTERVAL_NAME = 'alma-keepalive';
const KEEPALIVE_PERIOD_MINUTES = 25 / 60; // 25 seconds in minutes (chrome.alarms minimum is fine with fractional)
const PING_INTERVAL_MS = 20000;
const PONG_TIMEOUT_MS = 60000;
const CONNECT_TIMEOUT_MS = 20000;

let connectionState = 'disconnected'; // 'disconnected' | 'connecting' | 'connected'
let attachedTabs = new Set();
let config = { port: 23001, token: '' };
let pingTimer = null;
let reconnectTimer = null;
let lastPongTime = 0;
let connectStartedAt = 0;
let configLoadPromise = null;

// --- Initialization ---

function ensureConfigLoaded() {
    if (!configLoadPromise) {
        configLoadPromise = loadConfig();
    }
    return configLoadPromise;
}

async function init() {
    await ensureConfigLoaded();
    connect();
}

async function loadConfig() {
    // First try chrome.storage.local
    try {
        const stored = await chrome.storage.local.get(['relayPort', 'authToken']);
        if (stored.relayPort) config.port = stored.relayPort;
        if (stored.authToken) config.token = stored.authToken;
    } catch (e) {
        console.warn('[Alma Relay] Failed to load config from storage:', e);
    }

    // Also try auto-config from Alma server
    try {
        const response = await fetch(`http://127.0.0.1:${config.port}/api/browser-relay/config`);
        if (response.ok) {
            const autoConfig = await response.json();
            if (autoConfig.port) config.port = autoConfig.port;
            if (autoConfig.token) config.token = autoConfig.token;
            // Persist auto-config
            await chrome.storage.local.set({
                relayPort: config.port,
                authToken: config.token,
            });
        }
    } catch (e) {
        // Auto-config not available, use stored values
    }
}

// --- Badge Management ---

function updateBadge() {
    switch (connectionState) {
        case 'connected':
            chrome.action.setBadgeText({ text: 'ON' });
            chrome.action.setBadgeBackgroundColor({ color: '#4CAF50' });
            break;
        case 'connecting':
            chrome.action.setBadgeText({ text: '...' });
            chrome.action.setBadgeBackgroundColor({ color: '#FFC107' });
            break;
        case 'disconnected':
            chrome.action.setBadgeText({ text: 'OFF' });
            chrome.action.setBadgeBackgroundColor({ color: '#F44336' });
            break;
    }
}

// --- WebSocket Connection ---

function clearReconnectTimer() {
    if (reconnectTimer) {
        clearTimeout(reconnectTimer);
        reconnectTimer = null;
    }
}

function forceCloseCurrentSocket(reason, shouldScheduleReconnect = true) {
    const prev = ws;
    ws = null;
    connectStartedAt = 0;
    const wasConnected = connectionState === 'connected';
    connectionState = 'disconnected';
    stopPingTimer();
    if (wasConnected) {
        updateBadge();
    }
    if (prev) {
        try {
            prev.close(1000, reason);
        } catch {
            // ignore close errors on an already-broken socket
        }
    }
    if (shouldScheduleReconnect) {
        scheduleReconnect();
    }
}

// silent=true: background reconnect, don't flicker badge to "..."
function connect(silent = false) {
    clearReconnectTimer();

    if (ws) {
        if (ws.readyState === WebSocket.OPEN) {
            return;
        }
        if (ws.readyState === WebSocket.CONNECTING) {
            if (connectStartedAt && Date.now() - connectStartedAt > CONNECT_TIMEOUT_MS) {
                console.warn('[Alma Relay] WebSocket connect timed out, resetting...');
                forceCloseCurrentSocket('Connect timeout', false);
            } else {
                return;
            }
        } else {
            ws = null;
        }
    }

    connectionState = 'connecting';
    connectStartedAt = Date.now();
    if (!silent) {
        updateBadge();
    }

    const url = `ws://127.0.0.1:${config.port}/ws/browser-relay?token=${encodeURIComponent(config.token)}`;

    let socket;
    try {
        socket = new WebSocket(url);
        ws = socket;
    } catch (e) {
        console.error('[Alma Relay] Failed to create WebSocket:', e);
        connectionState = 'disconnected';
        connectStartedAt = 0;
        if (!silent) {
            updateBadge();
        }
        scheduleReconnect();
        return;
    }

    socket.onopen = () => {
        if (ws !== socket) {
            try {
                socket.close(1000, 'Superseded');
            } catch {
                // ignore
            }
            return;
        }
        console.log('[Alma Relay] Connected to Alma server');
        connectionState = 'connected';
        connectStartedAt = 0;
        reconnectDelay = 1000;
        lastPongTime = Date.now();
        updateBadge();
        sendStatus();
        startPingTimer();
    };

    socket.onmessage = event => {
        if (ws !== socket) return;
        lastPongTime = Date.now();
        handleMessage(event.data);
    };

    socket.onclose = event => {
        if (ws !== socket) return;
        const wasConnected = connectionState === 'connected';
        console.log('[Alma Relay] WebSocket closed:', event.code, event.reason);
        connectionState = 'disconnected';
        connectStartedAt = 0;
        ws = null;
        // Only update badge if we were previously connected (lost connection)
        // or if this was a non-silent attempt. Avoid flicker during background retries.
        if (wasConnected || !silent) {
            updateBadge();
        }
        stopPingTimer();
        scheduleReconnect();
    };

    socket.onerror = error => {
        if (ws !== socket) return;
        console.error('[Alma Relay] WebSocket error:', error);
    };
}

function disconnect() {
    clearReconnectTimer();
    const prev = ws;
    ws = null;
    connectStartedAt = 0;
    connectionState = 'disconnected';
    updateBadge();
    stopPingTimer();
    if (prev) {
        try {
            prev.close(1000, 'Manual disconnect');
        } catch {
            // ignore
        }
    }
}

function scheduleReconnect() {
    clearReconnectTimer();
    reconnectTimer = setTimeout(() => {
        reconnectTimer = null;
        if (connectionState === 'disconnected') {
            // Silent reconnect: don't flicker the badge
            connect(true);
        }
    }, reconnectDelay);

    reconnectDelay = Math.min(reconnectDelay * 2, MAX_RECONNECT_DELAY);
}

function send(data) {
    if (ws && ws.readyState === WebSocket.OPEN) {
        try {
            ws.send(JSON.stringify(data));
            return true;
        } catch (e) {
            console.warn('[Alma Relay] WebSocket send failed, reconnecting:', e);
            forceCloseCurrentSocket('Send failed', true);
            return false;
        }
    }
    return false;
}

// --- Ping / Pong ---

function startPingTimer() {
    stopPingTimer();
    lastPongTime = Date.now();
    pingTimer = setInterval(() => {
        if (!ws || ws.readyState !== WebSocket.OPEN) {
            if (!ws || ws.readyState === WebSocket.CLOSED || ws.readyState === WebSocket.CLOSING) {
                forceCloseCurrentSocket('Socket not open', true);
            }
            return;
        }
        // Check if we missed too many pongs (60s timeout)
        if (Date.now() - lastPongTime > PONG_TIMEOUT_MS) {
            console.warn('[Alma Relay] Pong timeout, reconnecting...');
            forceCloseCurrentSocket('Pong timeout', true);
            return;
        }
        send({ type: 'ping' });
    }, PING_INTERVAL_MS);
}

function stopPingTimer() {
    if (pingTimer) {
        clearInterval(pingTimer);
        pingTimer = null;
    }
}

// --- Keep-Alive via Alarms ---

function setupAlarms() {
    chrome.alarms.create(KEEPALIVE_INTERVAL_NAME, {
        periodInMinutes: KEEPALIVE_PERIOD_MINUTES,
    });

    chrome.alarms.onAlarm.addListener(async alarm => {
        if (alarm.name === KEEPALIVE_INTERVAL_NAME) {
            // Wait for initial config load before opening a socket on service-worker wake
            await ensureConfigLoaded();
            // This fires periodically to keep the service worker alive and recover stale sockets
            if (!ws || ws.readyState === WebSocket.CLOSED || ws.readyState === WebSocket.CLOSING) {
                ws = null;
                connectStartedAt = 0;
                connectionState = 'disconnected';
                stopPingTimer();
                connect(true);
            } else if (ws.readyState === WebSocket.CONNECTING) {
                if (connectStartedAt && Date.now() - connectStartedAt > CONNECT_TIMEOUT_MS) {
                    console.warn('[Alma Relay] Alarm detected stuck connecting socket, reconnecting...');
                    forceCloseCurrentSocket('Connect timeout', false);
                    connect(true);
                }
            } else if (ws.readyState === WebSocket.OPEN) {
                if (lastPongTime && Date.now() - lastPongTime > PONG_TIMEOUT_MS) {
                    console.warn('[Alma Relay] Alarm detected stale socket (pong timeout), reconnecting...');
                    forceCloseCurrentSocket('Alarm pong timeout', false);
                    connect(true);
                } else {
                    send({ type: 'ping' });
                }
            }
        }
    });
}

// --- Tab Listeners ---

function setupTabListeners() {
    chrome.tabs.onRemoved.addListener(tabId => {
        if (attachedTabs.has(tabId)) {
            attachedTabs.delete(tabId);
            sendStatus();
        }
    });
}

// --- Debugger Listeners ---

function setupDebuggerListeners() {
    chrome.debugger.onEvent.addListener((source, method, params) => {
        if (source.tabId && attachedTabs.has(source.tabId)) {
            // Auto-dismiss "Leave site?" and other JS dialogs (beforeunload, alert, confirm)
            if (method === 'Page.javascriptDialogOpening') {
                console.log(`[Alma Relay] Auto-dismissing dialog on tab ${source.tabId}: ${params?.type} "${(params?.message || '').substring(0, 60)}"`);
                chrome.debugger.sendCommand({ tabId: source.tabId }, 'Page.handleJavaScriptDialog', { accept: true }).catch(() => {});
            }
            send({
                type: 'cdp_event',
                tabId: source.tabId,
                method: method,
                params: params || {},
            });
        }
    });

    chrome.debugger.onDetach.addListener((source, reason) => {
        if (source.tabId) {
            attachedTabs.delete(source.tabId);
            sendStatus();
            console.log(`[Alma Relay] Debugger detached from tab ${source.tabId}: ${reason}`);
        }
    });
}

// --- Status ---

function sendStatus() {
    send({
        type: 'status',
        attachedTabs: Array.from(attachedTabs),
    });
}

// --- Message Handler ---

async function handleMessage(raw) {
    let msg;
    try {
        msg = JSON.parse(raw);
    } catch (e) {
        console.error('[Alma Relay] Invalid JSON:', raw);
        return;
    }

    // Handle ping/pong
    if (msg.type === 'ping') {
        send({ type: 'pong' });
        return;
    }
    if (msg.type === 'pong') {
        lastPongTime = Date.now();
        return;
    }

    // Handle command requests
    if (msg.id && msg.method) {
        try {
            const result = await executeCommand(msg.method, msg.params || {});
            send({ id: msg.id, result });
        } catch (e) {
            send({ id: msg.id, error: { message: e.message || String(e) } });
        }
    }
}

// --- Command Execution ---

async function executeCommand(method, params) {
    switch (method) {
        case 'tabs.list':
            return handleTabsList();

        case 'tabs.create':
            return handleTabsCreate(params);

        case 'tabs.close':
            return handleTabsClose(params);

        case 'tabs.navigate':
            return handleTabsNavigate(params);

        case 'tabs.screenshot':
            return handleTabsScreenshot(params);

        case 'debugger.attach':
            return handleDebuggerAttach(params);

        case 'debugger.detach':
            return handleDebuggerDetach(params);

        case 'cdp.send':
            return handleCdpSend(params);

        default:
            throw new Error(`Unknown method: ${method}`);
    }
}

async function handleTabsList() {
    const tabs = await chrome.tabs.query({});
    return tabs.map(tab => ({
        id: tab.id,
        url: tab.url,
        title: tab.title,
        active: tab.active,
        windowId: tab.windowId,
        index: tab.index,
        pinned: tab.pinned,
        audible: tab.audible,
        status: tab.status,
        attached: attachedTabs.has(tab.id),
    }));
}

async function handleTabsCreate(params) {
    const tab = await chrome.tabs.create({
        url: params.url || 'about:blank',
        active: params.active !== false,
    });
    return {
        id: tab.id,
        url: tab.url,
        title: tab.title,
        windowId: tab.windowId,
    };
}

async function handleTabsClose(params) {
    if (params?.tabId === undefined || params?.tabId === null) {
        throw new Error('tabId is required');
    }
    const tabId = params.tabId;
    if (attachedTabs.has(tabId)) {
        try {
            await chrome.debugger.detach({ tabId });
        } catch {
            // Tab may already be closing or detached
        }
        attachedTabs.delete(tabId);
    }
    try {
        await chrome.tabs.remove(tabId);
    } finally {
        attachedTabs.delete(tabId);
        sendStatus();
    }
    return { success: true, tabId };
}

async function handleTabsNavigate(params) {
    if (!params.tabId) throw new Error('tabId is required');
    if (!params.url) throw new Error('url is required');

    const tab = await chrome.tabs.update(params.tabId, { url: params.url });
    return {
        id: tab.id,
        url: tab.url,
        title: tab.title,
    };
}

async function handleTabsScreenshot(params) {
    let tabId = params.tabId;

    // If no tabId, find the active tab
    if (!tabId) {
        const [activeTab] = await chrome.tabs.query({ active: true, currentWindow: true });
        if (!activeTab?.id) {
            throw new Error('No active tab found');
        }
        tabId = activeTab.id;
    }

    // Use CDP Page.captureScreenshot — works without activeTab permission
    if (!attachedTabs.has(tabId)) {
        await chrome.debugger.attach({ tabId }, '1.3');
        attachedTabs.add(tabId);
        try {
            await chrome.debugger.sendCommand({ tabId }, 'Page.enable', {});
        } catch (_) {
            /* ignore */
        }
        sendStatus();
    }

    const result = await chrome.debugger.sendCommand({ tabId }, 'Page.captureScreenshot', {
        format: 'jpeg',
        quality: 80,
    });

    const tab = await chrome.tabs.get(tabId);

    // Get viewport dimensions
    let width = 0;
    let height = 0;
    try {
        const metrics = await chrome.debugger.sendCommand({ tabId }, 'Page.getLayoutMetrics', {});
        width = metrics.cssVisualViewport?.clientWidth || metrics.visualViewport?.clientWidth || 0;
        height = metrics.cssVisualViewport?.clientHeight || metrics.visualViewport?.clientHeight || 0;
    } catch (_) {
        /* ignore */
    }

    return {
        success: true,
        image_base64: result.data,
        width,
        height,
        url: tab.url || '',
        title: tab.title || '',
    };
}

async function handleDebuggerAttach(params) {
    if (!params.tabId) throw new Error('tabId is required');

    if (attachedTabs.has(params.tabId)) {
        return { alreadyAttached: true };
    }

    await chrome.debugger.attach({ tabId: params.tabId }, params.version || '1.3');
    attachedTabs.add(params.tabId);
    sendStatus();
    return { attached: true };
}

async function handleDebuggerDetach(params) {
    if (!params.tabId) throw new Error('tabId is required');

    if (!attachedTabs.has(params.tabId)) {
        return { alreadyDetached: true };
    }

    await chrome.debugger.detach({ tabId: params.tabId });
    attachedTabs.delete(params.tabId);
    sendStatus();
    return { detached: true };
}

async function handleCdpSend(params) {
    if (!params.tabId) throw new Error('tabId is required');
    if (!params.method) throw new Error('method is required');

    // Auto-attach if not already attached
    if (!attachedTabs.has(params.tabId)) {
        await chrome.debugger.attach({ tabId: params.tabId }, '1.3');
        attachedTabs.add(params.tabId);
        // Auto-dismiss "Leave site?" and other JS dialogs
        try {
            await chrome.debugger.sendCommand({ tabId: params.tabId }, 'Page.enable', {});
        } catch (e) {
            /* ignore */
        }
        sendStatus();
    }

    const result = await chrome.debugger.sendCommand({ tabId: params.tabId }, params.method, params.params || {});
    return result || {};
}

// --- Listen for config changes ---

chrome.storage.onChanged.addListener((changes, area) => {
    if (area === 'local') {
        let configChanged = false;
        if (changes.relayPort) {
            config.port = changes.relayPort.newValue;
            configChanged = true;
        }
        if (changes.authToken) {
            config.token = changes.authToken.newValue;
            configChanged = true;
        }
        if (configChanged) {
            // Reconnect with new config
            disconnect();
            connect();
        }
    }
});

// --- Message passing for popup/options ---

chrome.runtime.onMessage.addListener((message, sender, sendResponse) => {
    if (message.type === 'getStatus') {
        sendResponse({
            connectionState,
            attachedTabs: Array.from(attachedTabs),
            port: config.port,
        });
        return true;
    }

    if (message.type === 'reconnect') {
        disconnect();
        // Explicit reconnect from user: show "..." badge
        configLoadPromise = loadConfig();
        configLoadPromise.then(() => connect(false));
        sendResponse({ ok: true });
        return true;
    }

    if (message.type === 'attachTab') {
        handleDebuggerAttach({ tabId: message.tabId })
            .then(result => sendResponse({ ok: true, result }))
            .catch(e => sendResponse({ ok: false, error: e.message }));
        return true;
    }

    if (message.type === 'detachTab') {
        handleDebuggerDetach({ tabId: message.tabId })
            .then(result => sendResponse({ ok: true, result }))
            .catch(e => sendResponse({ ok: false, error: e.message }));
        return true;
    }

    return false;
});

// --- Start ---
// Register MV3 listeners synchronously at top-level so waking a suspended
// service worker for an alarm, tab removal, or debugger event never misses it.
setupAlarms();
setupTabListeners();
setupDebuggerListeners();
init();
