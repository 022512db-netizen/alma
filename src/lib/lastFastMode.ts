// New chats start with the Fast choice the user last made by hand. null =
// never chosen, so the provider's own default (e.g. the Codex plugin's
// setting) applies.
const KEY = 'alma.lastFastMode';

export function getLastFastMode(): boolean | null {
    try {
        const value = window.localStorage.getItem(KEY);
        if (value === 'true') return true;
        if (value === 'false') return false;
    } catch {
        // storage unavailable: no remembered choice
    }
    return null;
}

export function rememberFastMode(fast: boolean): void {
    try {
        window.localStorage.setItem(KEY, String(fast));
    } catch {
        // storage unavailable: the choice just isn't remembered
    }
}
