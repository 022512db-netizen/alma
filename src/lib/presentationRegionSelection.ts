export interface PresentationRegion {
    x: number;
    y: number;
    width: number;
    height: number;
}

interface ClientPoint {
    x: number;
    y: number;
}

export function presentationRegionFromClientPoints(
    bounds: Pick<DOMRect, 'left' | 'top' | 'width' | 'height'>,
    start: ClientPoint,
    end: ClientPoint,
    slideWidth: number,
    slideHeight: number
): PresentationRegion {
    const normalizedX = (clientX: number) => Math.min(1, Math.max(0, (clientX - bounds.left) / Math.max(1, bounds.width)));
    const normalizedY = (clientY: number) => Math.min(1, Math.max(0, (clientY - bounds.top) / Math.max(1, bounds.height)));
    const startX = normalizedX(start.x) * slideWidth;
    const endX = normalizedX(end.x) * slideWidth;
    const startY = normalizedY(start.y) * slideHeight;
    const endY = normalizedY(end.y) * slideHeight;
    return {
        x: Math.min(startX, endX),
        y: Math.min(startY, endY),
        width: Math.abs(endX - startX),
        height: Math.abs(endY - startY),
    };
}
