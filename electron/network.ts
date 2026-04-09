import { databaseService } from './database-sqlite';
import { Agent, ProxyAgent, buildConnector, type Dispatcher } from 'undici';
import * as dns from 'dns';
import { SocksClient } from 'socks';
import { HttpsProxyAgent } from 'https-proxy-agent';
import { SocksProxyAgent } from 'socks-proxy-agent';
import type { Agent as HttpAgent } from 'http';

export type ProxyType = 'http' | 'https' | 'socks5';

export interface ProxySettings {
    enabled: boolean;
    type: ProxyType;
    host: string;
    port: number;
    username?: string;
    password?: string;
}

export interface NetworkSettings {
    proxy: ProxySettings;
    timeout: number;
    retryAttempts: number;
    userAgent?: string;
    preferIpv4?: boolean;
}

const defaultNetworkSettings: NetworkSettings = {
    proxy: {
        enabled: false,
        type: 'http',
        host: '',
        port: 8080,
    },
    timeout: 30_000,
    retryAttempts: 3,
    userAgent: undefined,
    preferIpv4: false,
};

const clamp = (value: number, min: number, max: number): number => {
    if (!Number.isFinite(value)) return min;
    return Math.min(max, Math.max(min, value));
};

let cachedSettings: NetworkSettings = defaultNetworkSettings;
let lastLoadedAt = 0;
let cachedProxyDispatcher: Dispatcher | undefined;
let cachedDispatcherKey: string | undefined;

let cachedDnsLookup:
    | ((hostname: string, options: dns.LookupOneOptions, callback: (err: NodeJS.ErrnoException | null, address: string, family: number) => void) => void)
    | undefined;

export function normalizeProxySettings(proxy: unknown): ProxySettings {
    if (!proxy || typeof proxy !== 'object') {
        return { ...defaultNetworkSettings.proxy };
    }

    const { enabled, type, host, port, username, password } = proxy as Partial<ProxySettings>;
    return {
        enabled: Boolean(enabled),
        type: type === 'https' || type === 'socks5' ? type : 'http',
        host: typeof host === 'string' ? host : '',
        port: clamp(typeof port === 'number' ? port : Number(port), 1, 65535) || defaultNetworkSettings.proxy.port,
        username: typeof username === 'string' && username.length > 0 ? username : undefined,
        password: typeof password === 'string' && password.length > 0 ? password : undefined,
    };
}

function normalizeNetworkSettings(raw: unknown): NetworkSettings {
    if (!raw || typeof raw !== 'object') {
        return { ...defaultNetworkSettings };
    }

    const source = raw as Partial<NetworkSettings>;

    return {
        proxy: normalizeProxySettings((source as Record<string, unknown>).proxy),
        timeout: clamp(typeof source.timeout === 'number' ? source.timeout : Number(source.timeout), 5_000, 120_000) || defaultNetworkSettings.timeout,
        retryAttempts: clamp(typeof source.retryAttempts === 'number' ? source.retryAttempts : Number(source.retryAttempts), 0, 10) || 0,
        userAgent: typeof source.userAgent === 'string' && source.userAgent.trim().length > 0 ? source.userAgent.trim() : undefined,
        preferIpv4: typeof source.preferIpv4 === 'boolean' ? source.preferIpv4 : defaultNetworkSettings.preferIpv4,
    };
}

function loadSettingsFromStore(): NetworkSettings {
    try {
        const stored = databaseService.getSettings();
        if (!stored) {
            return { ...defaultNetworkSettings };
        }
        const parsed = JSON.parse(stored.settingsData);
        const network = (parsed && typeof parsed === 'object' ? parsed.network : undefined) as unknown;
        return normalizeNetworkSettings(network);
    } catch (error) {
        console.warn('Failed to read network settings, falling back to defaults:', error);
        return { ...defaultNetworkSettings };
    }
}

export function getNetworkSettings(): NetworkSettings {
    const now = Date.now();
    if (now - lastLoadedAt > 5_000) {
        cachedSettings = loadSettingsFromStore();
        lastLoadedAt = now;
    }
    return cachedSettings;
}

function disposeCachedDispatcher(): void {
    if (cachedProxyDispatcher) {
        const dispatcher = cachedProxyDispatcher;
        cachedProxyDispatcher = undefined;
        cachedDispatcherKey = undefined;
        dispatcher
            .close()
            .catch(error => {
                console.warn('Failed to close proxy dispatcher', error);
            })
            .finally(() => undefined);
    }

    cachedDnsLookup = undefined;
}

export function invalidateNetworkSettingsCache(): void {
    lastLoadedAt = 0;
    disposeCachedDispatcher();
}

function buildProxyUrl(proxy: ProxySettings): string {
    const protocol = proxy.type === 'https' ? 'https' : 'http';
    const credentials = proxy.username ? `${encodeURIComponent(proxy.username)}${proxy.password ? `:${encodeURIComponent(proxy.password)}` : ''}@` : '';
    return `${protocol}://${credentials}${proxy.host}:${proxy.port}`;
}

function createHttpProxyDispatcher(proxy: ProxySettings): Dispatcher {
    return new ProxyAgent({
        uri: buildProxyUrl(proxy),
    });
}

function createSocksProxyDispatcher(proxy: ProxySettings): Dispatcher {
    const tlsConnector = buildConnector({ allowH2: false });
    return new Agent({
        connect: (opts, callback) => {
            const host = opts.hostname ?? opts.host;
            const port = typeof opts.port === 'number' ? opts.port : Number(opts.port) || (opts.protocol === 'https:' ? 443 : 80);

            SocksClient.createConnection({
                proxy: {
                    host: proxy.host,
                    port: proxy.port,
                    type: 5,
                    userId: proxy.username,
                    password: proxy.password,
                },
                command: 'connect',
                destination: { host, port },
            })
                .then(({ socket }) => {
                    socket.setKeepAlive(true, 60_000);

                    const cleanupOnError = (error: unknown) => {
                        socket.destroy();
                        callback(error as Error, null);
                    };

                    if (opts.protocol === 'https:') {
                        const servername = opts.servername ?? host;
                        const tlsOptions = {
                            ...opts,
                            servername,
                            host,
                            hostname: host,
                            httpSocket: socket,
                        } as Parameters<typeof tlsConnector>[0];
                        tlsOptions.port = String(port);

                        tlsConnector(tlsOptions, (err, tlsSocket) => {
                            if (err) {
                                cleanupOnError(err);
                                return;
                            }
                            tlsSocket.setKeepAlive(true, 60_000);
                            callback(null, tlsSocket);
                        });
                    } else {
                        callback(null, socket);
                    }
                })
                .catch(error => {
                    callback(error as Error, null);
                });
        },
    });
}

function createProxyDispatcher(proxy: ProxySettings): Dispatcher {
    return proxy.type === 'socks5' ? createSocksProxyDispatcher(proxy) : createHttpProxyDispatcher(proxy);
}

function getProxyDispatcher(settings: NetworkSettings): Dispatcher | undefined {
    const proxy = settings.proxy;
    if (!proxy.enabled || !proxy.host || !proxy.port) {
        return undefined;
    }

    const key = JSON.stringify([proxy.type, proxy.host, proxy.port, proxy.username, proxy.password, settings.preferIpv4]);
    if (cachedProxyDispatcher && cachedDispatcherKey === key) {
        return cachedProxyDispatcher;
    }

    disposeCachedDispatcher();

    cachedDispatcherKey = key;
    cachedProxyDispatcher = createProxyDispatcher(proxy);

    if (settings.preferIpv4) {
        cachedDnsLookup = (hostname, options, callback) => dns.lookup(hostname, { ...options, family: 4, verbatim: true }, callback);
    }

    return cachedProxyDispatcher;
}

/**
 * Get the undici proxy Dispatcher for use with discord.js REST client.
 * Returns undefined if proxy is not enabled.
 */
export function getProxyUndiciDispatcher(): Dispatcher | undefined {
    const settings = getNetworkSettings();
    return getProxyDispatcher(settings);
}

/**
 * Create a Node.js http.Agent for the configured proxy.
 * Used by libraries (like ws) that need a standard Node.js agent for proxy support.
 * Returns undefined if proxy is not enabled.
 */
export function getProxyNodeAgent(): HttpAgent | undefined {
    const settings = getNetworkSettings();
    const proxy = settings.proxy;
    if (!proxy.enabled || !proxy.host || !proxy.port) {
        return undefined;
    }

    if (proxy.type === 'socks5') {
        const auth = proxy.username ? `${proxy.username}:${proxy.password || ''}` : undefined;
        return new SocksProxyAgent(`socks5://${auth ? auth + '@' : ''}${proxy.host}:${proxy.port}`);
    }

    const proxyUrl = buildProxyUrl(proxy);
    return new HttpsProxyAgent(proxyUrl);
}

const baseFetch: typeof fetch = globalThis.fetch.bind(globalThis);

type InternalRequestInit = RequestInit & { dispatcher?: Dispatcher };

const delay = (ms: number) => new Promise(resolve => setTimeout(resolve, ms));

function createAbortController(signal: AbortSignal | null | undefined, timeoutMs: number) {
    const controller = new AbortController();
    let timedOut = false;
    let abortedExternally = false;
    const timeoutId = setTimeout(() => {
        timedOut = true;
        controller.abort(new Error('Request timeout'));
    }, timeoutMs);

    const onAbort = () => {
        abortedExternally = true;
        if (!controller.signal.aborted) {
            controller.abort(signal?.reason);
        }
    };

    if (signal) {
        if (signal.aborted) {
            onAbort();
        } else {
            signal.addEventListener('abort', onAbort);
        }
    }

    return {
        signal: controller.signal,
        timedOut: () => timedOut,
        abortedExternally: () => abortedExternally,
        cleanup: () => {
            clearTimeout(timeoutId);
            if (signal) {
                signal.removeEventListener('abort', onAbort);
            }
        },
    };
}

function shouldRetryResponse(response: Response): boolean {
    if (response.ok) return false;
    const status = response.status;
    return status === 408 || status === 425 || status === 429 || status >= 500;
}

function getRetryDelay(attempt: number): number {
    const base = 250 * Math.pow(2, attempt);
    return clamp(base, 250, 5_000);
}

function isAbortError(error: unknown): boolean {
    return Boolean(error && typeof error === 'object' && 'name' in error && (error as { name: string }).name === 'AbortError');
}

export const networkFetch: typeof fetch = async (input, init = {}) => {
    if (input instanceof Request) {
        console.warn('networkFetch received a Request object; falling back to native fetch without overrides.');
        return baseFetch(input, init);
    }

    const settings = getNetworkSettings();
    const headers = new Headers(init.headers ?? undefined);
    if (settings.userAgent) {
        headers.set('User-Agent', settings.userAgent);
    }

    const dispatcher = getProxyDispatcher(settings);
    const dnsLookup = settings.preferIpv4 ? cachedDnsLookup : undefined;
    const retries = clamp(settings.retryAttempts, 0, 10);
    const timeoutMs = clamp(settings.timeout, 1_000, 300_000);

    let attempt = 0;
    let lastError: unknown;

    while (attempt <= retries) {
        const abortController = createAbortController(init.signal, timeoutMs);
        try {
            const response = await baseFetch(input, {
                ...init,
                headers,
                dispatcher,
                dns: dnsLookup ? { lookup: dnsLookup } : undefined,
                signal: abortController.signal,
            } as InternalRequestInit);

            if (!shouldRetryResponse(response) || attempt === retries) {
                return response;
            }

            lastError = new Error(`HTTP ${response.status}`);
            await response.arrayBuffer().catch(() => undefined);
        } catch (error) {
            lastError = error;
            const abortTriggered = isAbortError(error);
            if (abortController.abortedExternally() || (abortTriggered && !abortController.timedOut())) {
                throw error;
            }
            if (attempt === retries) {
                throw error;
            }
        } finally {
            abortController.cleanup();
        }

        await delay(getRetryDelay(attempt));
        attempt += 1;
    }

    throw lastError instanceof Error ? lastError : new Error('Network request failed');
};

/**
 * Wrap a custom fetch function with proxy support.
 * If customFetch is provided, it will be called with the proxy dispatcher added to the options.
 * If customFetch is not provided, networkFetch will be used.
 *
 * @param customFetch - Optional custom fetch function to wrap
 * @returns A fetch function that applies proxy settings
 */
export function wrapFetchWithProxy(customFetch?: typeof fetch): typeof fetch {
    if (!customFetch) {
        return networkFetch;
    }

    return async (input: RequestInfo | URL, init?: RequestInit): Promise<Response> => {
        const settings = getNetworkSettings();
        const dispatcher = getProxyDispatcher(settings);

        // Add User-Agent if configured
        const headers = new Headers(init?.headers ?? undefined);
        if (settings.userAgent) {
            headers.set('User-Agent', settings.userAgent);
        }

        // Call the custom fetch with the proxy dispatcher
        return customFetch(input, {
            ...init,
            headers,
            dispatcher,
        } as InternalRequestInit);
    };
}

export interface ProxyTestResult {
    ok: boolean;
    status?: number;
    latencyMs?: number;
    ip?: string;
    countryCode?: string;
    countryFlag?: string;
    error?: string;
}

const DEFAULT_PROXY_TEST_URL = 'https://icanhazip.com';

/**
 * Build Electron session proxy configuration from network settings.
 * Returns proxy config for use with session.setProxy().
 */
export function buildElectronProxyConfig(): Electron.ProxyConfig {
    const settings = getNetworkSettings();
    const proxy = settings.proxy;

    if (!proxy.enabled || !proxy.host || !proxy.port) {
        return { mode: 'direct' as const };
    }

    // Build proxy rules string
    // Format: [<scheme>=]<uri>[;<uri>...]
    // For SOCKS5: socks5://host:port
    // For HTTP/HTTPS: http://host:port (works for both http and https targets)
    let proxyUrl: string;
    if (proxy.type === 'socks5') {
        proxyUrl = `socks5://${proxy.host}:${proxy.port}`;
    } else {
        // HTTP and HTTPS proxies use the same format
        proxyUrl = `http://${proxy.host}:${proxy.port}`;
    }

    return {
        mode: 'fixed_servers' as const,
        proxyRules: proxyUrl,
    };
}

/**
 * Apply proxy settings to an Electron session.
 * Call this after creating a BrowserWindow to route its traffic through the configured proxy.
 */
export async function applyProxyToSession(session: Electron.Session): Promise<void> {
    const proxyConfig = buildElectronProxyConfig();
    await session.setProxy(proxyConfig);
}

/**
 * Set up proxy authentication for a webContents.
 * Call this after creating a BrowserWindow to handle proxy authentication.
 */
export function setupProxyAuth(webContents: Electron.WebContents): void {
    const settings = getNetworkSettings();
    const proxy = settings.proxy;

    if (proxy.enabled && proxy.username) {
        webContents.on('login', (event, _details, authInfo, callback) => {
            // Only respond to proxy authentication requests
            if (authInfo.isProxy) {
                event.preventDefault();
                callback(proxy.username!, proxy.password || '');
            }
        });
    }
}

export async function testProxyConnection(proxy: ProxySettings, testUrl: string = DEFAULT_PROXY_TEST_URL, timeoutMs = 8_000): Promise<ProxyTestResult> {
    const normalized = normalizeProxySettings(proxy);
    if (!normalized.enabled) {
        return { ok: false, error: 'Proxy disabled' };
    }
    if (!normalized.host || !normalized.port) {
        return { ok: false, error: 'Proxy host/port required' };
    }

    const dispatcher = createProxyDispatcher(normalized);
    const controller = new AbortController();
    const timeoutId = setTimeout(() => controller.abort(new Error('Proxy test timeout')), timeoutMs);
    const started = Date.now();

    try {
        const response = await baseFetch(testUrl, {
            dispatcher,
            signal: controller.signal,
        } as InternalRequestInit);

        const latencyMs = Date.now() - started;
        if (response.ok) {
            let ip: string | undefined;
            try {
                ip = (await response.text()).trim();
            } catch {
                ip = undefined;
            }
            let countryCode: string | undefined;
            if (ip) {
                try {
                    const countryRes = await baseFetch(`https://api.country.is/${encodeURIComponent(ip)}`, {
                        dispatcher,
                        signal: controller.signal,
                    } as InternalRequestInit);
                    if (countryRes.ok) {
                        const json = (await countryRes.json()) as { country?: string };
                        countryCode = json.country;
                    }
                } catch {
                    // ignore country lookup errors
                }
            }
            const countryFlag =
                countryCode && countryCode.length === 2
                    ? String.fromCodePoint(
                          ...countryCode
                              .toUpperCase()
                              .split('')
                              .map(c => 0x1f1e6 - 65 + c.charCodeAt(0))
                      )
                    : undefined;
            return { ok: true, status: response.status, latencyMs, ip, countryCode, countryFlag };
        }
        return { ok: false, status: response.status, latencyMs, error: `HTTP ${response.status}` };
    } catch (error) {
        return { ok: false, error: error instanceof Error ? error.message : String(error) };
    } finally {
        clearTimeout(timeoutId);
        // Ensure we don't leak sockets
        if (typeof dispatcher.close === 'function') {
            await dispatcher.close().catch(() => undefined);
        }
    }
}

// ============================================================================
// Stream Chunk Timeout Utilities
// ============================================================================

/**
 * Error thrown when no data is received from a stream within the timeout period.
 * This typically happens when the API provider runs out of quota or encounters
 * an internal error after the connection has been established.
 */
export class StreamChunkTimeoutError extends Error {
    constructor(timeoutMs: number) {
        super(
            `Stream stalled: no data received for ${Math.round(timeoutMs / 1000)}s. This may indicate the API provider has run out of quota or encountered an internal error.`
        );
        this.name = 'StreamChunkTimeoutError';
    }
}

/** Default timeout (in ms) to wait for each stream chunk before considering the stream stalled. */
const DEFAULT_STREAM_CHUNK_TIMEOUT_MS = 90_000; // 90 seconds — generous for slow models / thinking

/**
 * Wraps an async iterable (e.g. OpenAI SDK stream) with a per-chunk timeout.
 * If no new chunk arrives within `timeoutMs`, a `StreamChunkTimeoutError` is thrown.
 *
 * Usage:
 * ```ts
 * const stream = await client.chat.completions.create(payload);
 * for await (const chunk of withStreamChunkTimeout(stream)) { ... }
 * ```
 */
export async function* withStreamChunkTimeout<T>(source: AsyncIterable<T>, timeoutMs: number = DEFAULT_STREAM_CHUNK_TIMEOUT_MS): AsyncGenerator<T> {
    const iterator = source[Symbol.asyncIterator]();

    while (true) {
        let timeoutId: ReturnType<typeof setTimeout> | undefined;
        try {
            const result = await Promise.race([
                iterator.next(),
                new Promise<never>((_, reject) => {
                    timeoutId = setTimeout(() => reject(new StreamChunkTimeoutError(timeoutMs)), timeoutMs);
                    // Allow the timer to not keep the process alive
                    if (typeof timeoutId === 'object' && 'unref' in timeoutId) {
                        (timeoutId as NodeJS.Timeout).unref();
                    }
                }),
            ]);

            if (result.done) {
                return;
            }

            yield result.value;
        } finally {
            if (timeoutId !== undefined) {
                clearTimeout(timeoutId);
            }
        }
    }
}

/**
 * Same as `withStreamChunkTimeout` but for ReadableStreamDefaultReader.
 * Wraps `reader.read()` calls with a per-read timeout.
 */
export async function readWithTimeout(
    reader: ReadableStreamDefaultReader<Uint8Array>,
    timeoutMs: number = DEFAULT_STREAM_CHUNK_TIMEOUT_MS
): Promise<ReadableStreamReadResult<Uint8Array>> {
    let timeoutId: ReturnType<typeof setTimeout> | undefined;
    try {
        return await Promise.race([
            reader.read(),
            new Promise<never>((_, reject) => {
                timeoutId = setTimeout(() => reject(new StreamChunkTimeoutError(timeoutMs)), timeoutMs);
                if (typeof timeoutId === 'object' && 'unref' in timeoutId) {
                    (timeoutId as NodeJS.Timeout).unref();
                }
            }),
        ]);
    } finally {
        if (timeoutId !== undefined) {
            clearTimeout(timeoutId);
        }
    }
}

// ============================================================================
// SSE Debug Event Emitter — streams raw SSE lines to debug UI
// ============================================================================

export interface SSEDebugEvent {
    line: string;
    source: 'api' | 'injected' | 'delta';
}

type SSEDebugListener = (event: SSEDebugEvent) => void;
const _sseDebugListeners = new Set<SSEDebugListener>();

// File logging — only active when debug panel is open (listener connected)
import * as fs from 'fs';
import * as path from 'path';
import { app } from 'electron';

let _sseDebugLogStream: fs.WriteStream | null = null;
let _sseDebugLogStartTime: number | null = null;

function startDebugLog() {
    if (_sseDebugLogStream) return;
    const logDir = app?.getPath?.('userData') ?? '/tmp';
    const logPath = path.join(logDir, 'sse-debug.log');
    _sseDebugLogStream = fs.createWriteStream(logPath, { flags: 'w' });
    _sseDebugLogStartTime = Date.now();
    _sseDebugLogStream.write(`# SSE Debug Log — started ${new Date().toISOString()}\n`);
    console.log(`[SSE Debug] Logging to ${logPath}`);
}

function stopDebugLog() {
    if (_sseDebugLogStream) {
        _sseDebugLogStream.end();
        _sseDebugLogStream = null;
        _sseDebugLogStartTime = null;
    }
}

export function onSSEDebugEvent(listener: SSEDebugListener): () => void {
    _sseDebugListeners.add(listener);
    startDebugLog();
    return () => {
        _sseDebugListeners.delete(listener);
        // Stop file logging when no listeners remain (debug panel closed)
        if (_sseDebugListeners.size === 0) {
            stopDebugLog();
        }
    };
}

export function emitSSEDebug(line: string, source: SSEDebugEvent['source'] = 'api') {
    // Only log/emit when debug panel is open (has listeners or log stream active)
    if (!_sseDebugLogStream && _sseDebugListeners.size === 0) return;

    if (_sseDebugLogStream) {
        const elapsed = _sseDebugLogStartTime ? ((Date.now() - _sseDebugLogStartTime) / 1000).toFixed(2) : '0.00';
        _sseDebugLogStream.write(`${elapsed}s [${source}] ${line}\n`);
    }

    if (_sseDebugListeners.size > 0) {
        const event: SSEDebugEvent = { line, source };
        for (const listener of _sseDebugListeners) {
            listener(event);
        }
    }
}

/** Emit delta tracker output to the debug stream so it appears alongside SSE events */
export function emitDebugDelta(deltas: Array<{ type: string; partIndex?: number; [k: string]: unknown }>) {
    if ((_sseDebugListeners.size === 0 && !_sseDebugLogStream) || deltas.length === 0) return;
    for (const d of deltas) {
        emitSSEDebug(JSON.stringify(d), 'delta');
    }
}

/** Emit a snapshot of current streaming parts for diagnostic purposes */
export function emitDebugPartsSnapshot(label: string, parts: Array<{ type?: string; state?: string; toolCallId?: string }>) {
    if (!_sseDebugLogStream) return;
    const summary = parts.map((p, i) => `[${i}]${p.type || '?'}(${p.state || '-'}${p.toolCallId ? ',' + p.toolCallId.slice(-8) : ''})`).join(' ');
    emitSSEDebug(`PARTS_SNAPSHOT ${label}: ${parts.length} parts — ${summary}`, 'delta');
}

// ============================================================================
// OpenAI Stream Fix Utilities
// ============================================================================

export function fixSSELine(line: string): string {
    if (!line.startsWith('data: ')) return line;
    const dataStr = line.slice(6).trim();
    if (dataStr === '[DONE]') return line;
    try {
        const data = JSON.parse(dataStr);
        if (data && typeof data === 'object' && data.object === 'chat.completion.chunk' && !data.choices) {
            data.choices = [];
            return `data: ${JSON.stringify(data)}`;
        }
    } catch (e) {
        // ignore JSON parse errors
    }
    return line;
}

export function createOpenAIStreamFixTransform(): TransformStream<Uint8Array, Uint8Array> {
    let buffer = '';
    const decoder = new TextDecoder();
    const encoder = new TextEncoder();

    // State to track if we've initialized active reasoning for an item_id
    const seenReasoningItems = new Set<string>();

    return new TransformStream({
        transform(chunk, controller) {
            buffer += decoder.decode(chunk, { stream: true });
            const lines = buffer.split('\n');
            buffer = lines.pop() || '';
            for (const line of lines) {
                // Emit every raw SSE line to debug listeners (before any transformation)
                if (line.length > 0) {
                    emitSSEDebug(line, 'api');
                    // Notify that SSE data is flowing — keeps inactivity timer alive
                    // even when readUIMessageStream isn't yielding UIMessage updates
                    _onSSEActivity?.();
                }

                if (!line.startsWith('data: ')) {
                    controller.enqueue(encoder.encode(line + '\n'));
                    continue;
                }

                const dataStr = line.slice(6).trim();
                if (dataStr === '[DONE]') {
                    controller.enqueue(encoder.encode(line + '\n'));
                    continue;
                }

                let modified = false;
                try {
                    const data = JSON.parse(dataStr);

                    // 1. Fix missing choices for standard chat completions
                    if (data && typeof data === 'object' && data.object === 'chat.completion.chunk') {
                        if (!data.choices) {
                            data.choices = [];
                            modified = true;
                        } else if (Array.isArray(data.choices)) {
                            // Fix for Copilot custom delta fields like reasoning-delta
                            for (const choice of data.choices) {
                                if (choice.delta && typeof choice.delta === 'object') {
                                    if ('reasoning-delta' in choice.delta) {
                                        choice.delta.reasoning_content = choice.delta['reasoning-delta'];
                                        delete choice.delta['reasoning-delta'];
                                        modified = true;
                                    }
                                    if ('summaryParts' in choice.delta) {
                                        // Some copilot streams send summaryParts in standard chat delta
                                        if (Array.isArray(choice.delta.summaryParts) && choice.delta.summaryParts.length > 0) {
                                            const summaryText = choice.delta.summaryParts.map((p: Record<string, unknown>) => p.text || '').join('');
                                            if (summaryText) {
                                                choice.delta.reasoning_content = (choice.delta.reasoning_content || '') + summaryText;
                                            }
                                        }
                                        delete choice.delta.summaryParts;
                                        modified = true;
                                    }
                                }
                            }
                        }
                    }

                    // 2. Track reasoning items that were properly added by the API
                    // so we don't inject duplicates below.
                    if (data && data.type === 'response.output_item.added' && data.item && data.item.type === 'reasoning' && data.item.id) {
                        seenReasoningItems.add(data.item.id);
                    }

                    // 3. Fix Copilot Responses API missing output_item.added for reasoning
                    // Only inject if the API didn't already send a proper output_item.added
                    if (data && data.item_id && typeof data.type === 'string' && data.type.startsWith('response.reasoning_')) {
                        if (!seenReasoningItems.has(data.item_id)) {
                            seenReasoningItems.add(data.item_id);
                            // Inject the missing item added chunk BEFORE the reasoning delta
                            const fakeItemAdded = {
                                type: 'response.output_item.added',
                                item: {
                                    id: data.item_id,
                                    type: 'reasoning',
                                    encrypted_content: '',
                                },
                            };
                            const injectedLine = `data: ${JSON.stringify(fakeItemAdded)}`;
                            emitSSEDebug(injectedLine, 'injected');
                            controller.enqueue(encoder.encode(injectedLine + '\n'));
                        }
                    }

                    // 4. Fix Copilot Responses API sending output_item.done for reasoning
                    // without a preceding output_item.added — inject the missing added event.
                    if (
                        data &&
                        data.type === 'response.output_item.done' &&
                        data.item &&
                        data.item.type === 'reasoning' &&
                        data.item.id &&
                        !seenReasoningItems.has(data.item.id)
                    ) {
                        seenReasoningItems.add(data.item.id);
                        const fakeItemAdded = {
                            type: 'response.output_item.added',
                            item: {
                                id: data.item.id,
                                type: 'reasoning',
                                encrypted_content: '',
                            },
                        };
                        const injectedLine = `data: ${JSON.stringify(fakeItemAdded)}`;
                        emitSSEDebug(injectedLine, 'injected');
                        controller.enqueue(encoder.encode(injectedLine + '\n'));
                    }

                    // Notify when function_call_arguments are done (tool call complete)
                    if (data && data.type === 'response.function_call_arguments.done' && data.item_id && _onFunctionCallDone) {
                        try {
                            _onFunctionCallDone(data.item_id);
                        } catch {
                            // ignore
                        }
                    }

                    if (modified) {
                        controller.enqueue(encoder.encode(`data: ${JSON.stringify(data)}\n`));
                        continue;
                    }
                } catch (e) {
                    // Ignore JSON parse errors
                }

                // If not handled by custom logic above, process with standard fixSSELine
                if (!modified) {
                    controller.enqueue(encoder.encode(fixSSELine(line) + '\n'));
                }
            }
        },
        flush(controller) {
            if (buffer) {
                controller.enqueue(encoder.encode(fixSSELine(buffer)));
            }
        },
    });
}

/** Callback set for notifying when function call arguments are done (for flushing) */
type FunctionCallDoneCallback = (itemId: string) => void;
let _onFunctionCallDone: FunctionCallDoneCallback | null = null;

export function setOnFunctionCallDone(cb: FunctionCallDoneCallback | null) {
    _onFunctionCallDone = cb;
}

/** Callback to notify that raw SSE data is arriving (stream is alive even if readUIMessageStream isn't yielding) */
let _onSSEActivity: (() => void) | null = null;

export function setOnSSEActivity(cb: (() => void) | null) {
    _onSSEActivity = cb;
}

export function wrapFetchWithOpenAIStreamFix(originalFetch: typeof fetch): typeof fetch {
    return async (input, init) => {
        const response = await originalFetch(input, init);
        if (!response.body) return response;

        const contentType = response.headers.get('content-type') || '';
        if (contentType.includes('text/event-stream')) {
            const transform = createOpenAIStreamFixTransform();
            const newBody = response.body.pipeThrough(transform);
            return new Response(newBody, {
                status: response.status,
                statusText: response.statusText,
                headers: response.headers,
            });
        }
        return response;
    };
}
