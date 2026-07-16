/**
 * Shared flag: is the artifact sidebar's Browser panel currently visible to the
 * user? The renderer reports this (iab:browser-visible → main.ts); iabManager
 * reads it to decide whether to auto-show the floating PIP mirror (only when the
 * user CAN'T already see the page). Kept in its own module to avoid a circular
 * import between main.ts and iabManager.
 */

let visible = false;

export function setBrowserPanelVisible(v: boolean): void {
    visible = v;
}

export function isBrowserPanelVisible(): boolean {
    return visible;
}
