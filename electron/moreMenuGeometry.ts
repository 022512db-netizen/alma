export interface MenuRectangle {
    x: number;
    y: number;
    width: number;
    height: number;
}

// DOM rectangles are CSS viewport pixels; BrowserWindow bounds are screen DIP.
// Device scale factor is deliberately NOT part of this conversion.
export function menuTriggerToScreen(rect: MenuRectangle, contentOrigin: { x: number; y: number }, zoom: number): MenuRectangle {
    return {
        x: Math.round(contentOrigin.x + rect.x * zoom),
        y: Math.round(contentOrigin.y + rect.y * zoom),
        width: Math.round(rect.width * zoom),
        height: Math.round(rect.height * zoom),
    };
}

export function menuSizeToScreen(width: number, height: number, zoom: number) {
    return { width: Math.max(80, Math.ceil(width * zoom)), height: Math.max(40, Math.ceil(height * zoom)) };
}

export function menuHorizontalPosition(centerX: number, width: number, workArea: MenuRectangle, owner: MenuRectangle | null, popupZoom: number): number {
    const displayMin = workArea.x + 4;
    const displayMax = workArea.x + workArea.width - width - 4;
    // The native window includes a 16 CSS-pixel transparent shadow gutter.
    // Keep the actual bubble in its owner, without clipping that shadow.
    const min = Math.ceil(owner ? Math.max(displayMin, owner.x - 16 * popupZoom + 4) : displayMin);
    const max = Math.floor(owner ? Math.min(displayMax, owner.x + owner.width + 16 * popupZoom - width - 4) : displayMax);
    const desired = centerX - Math.round(width / 2);
    return Math.round(max >= min ? Math.max(min, Math.min(desired, max)) : Math.max(displayMin, Math.min(desired, displayMax)));
}
