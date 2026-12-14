export interface BrowserAutoPipSettings {
    chat?: {
        browserAutoPip?: unknown;
    };
    computerUsePipEnabled?: unknown;
}

/**
 * Effective browser auto-PiP state: `chat.browserAutoPip` when explicitly set,
 * otherwise inherits `computerUsePipEnabled` (default on) so disabling PiP via
 * `computerUsePipEnabled=false` also stops browser auto-PiP (Discord: cheng).
 */
export function isBrowserAutoPipEnabled(data: BrowserAutoPipSettings | null | undefined): boolean {
    if (typeof data?.chat?.browserAutoPip === 'boolean') {
        return data.chat.browserAutoPip;
    }
    return data?.computerUsePipEnabled !== false;
}
