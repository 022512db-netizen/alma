/* eslint-disable @typescript-eslint/no-unused-vars, @typescript-eslint/no-explicit-any */
/**
 * Sentry shim for headless mode.
 * Replaces `@sentry/electron/main` so observability.ts can be imported
 * without pulling in the real Sentry Electron SDK.
 */

export function init(_options?: { beforeSend?: (event: any, hint?: any) => any; [key: string]: unknown }): void {}
export function captureException(_error: any, _hint?: any): string {
    return '';
}
export function captureMessage(_message: string, _level?: any): string {
    return '';
}
export function captureEvent(_event: any): string {
    return '';
}
export function addBreadcrumb(_breadcrumb: any): void {}
export function setUser(_user: any): void {}
export function setTag(_key: string, _value: string): void {}
export function setExtra(_key: string, _extra: any): void {}
export function setContext(_name: string, _context: any): void {}
export function withScope(_callback: (scope: any) => void): void {
    _callback({
        setTag() {},
        setExtra() {},
        setUser() {},
        setLevel() {},
        setFingerprint() {},
        addBreadcrumb() {},
    });
}
export function startSpan(_context: any, _callback: any): any {
    return typeof _callback === 'function' ? _callback({}) : undefined;
}
export function flush(_timeout?: number): Promise<boolean> {
    return Promise.resolve(true);
}
export function close(_timeout?: number): Promise<boolean> {
    return Promise.resolve(true);
}
export function isInitialized(): boolean {
    return false;
}

export default {
    init,
    captureException,
    captureMessage,
    captureEvent,
    addBreadcrumb,
    setUser,
    setTag,
    setExtra,
    setContext,
    withScope,
    startSpan,
    flush,
    close,
    isInitialized,
};
