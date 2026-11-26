/**
 * No-op Sentry shim for the browser Web UI / connected.html renderer,
 * replacing the retired `@sentry/electron/renderer` dependency.
 */

export interface SentryScope {
    setTag(key: string, value: string): void;
    setExtra(key: string, value: unknown): void;
    setUser(user: unknown): void;
    setLevel(level: string): void;
    setFingerprint(fingerprint: string[]): void;
    addBreadcrumb(breadcrumb: unknown): void;
}

export interface SentryEvent {
    request?: {
        headers?: Record<string, string>;
    };
    [key: string]: unknown;
}

export interface SentryInitOptions {
    beforeSend?: (event: SentryEvent, hint?: unknown) => SentryEvent | null;
    [key: string]: unknown;
}

export function init(_options?: SentryInitOptions): void {}

export function captureException(_error: unknown, _hint?: Record<string, unknown>): string {
    return '';
}

export function captureMessage(_message: string, _level?: string): string {
    return '';
}

export function browserTracingIntegration(): Record<string, unknown> {
    return {};
}

export function replayIntegration(_options?: Record<string, unknown>): Record<string, unknown> {
    return {};
}

export function withScope(callback: (scope: SentryScope) => void): void {
    callback({
        setTag() {},
        setExtra() {},
        setUser() {},
        setLevel() {},
        setFingerprint() {},
        addBreadcrumb() {},
    });
}
