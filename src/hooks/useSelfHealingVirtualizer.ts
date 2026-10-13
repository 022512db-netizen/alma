import { useEffect } from 'react';
import { observeElementRect, useVirtualizer, type PartialKeys, type Rect, type Virtualizer, type VirtualizerOptions } from '@tanstack/react-virtual';

/**
 * `useVirtualizer` for the always-mounted sidebar thread lists, plus a net
 * under the one state it cannot get out of by itself: rows in the data, room
 * on screen, and nothing rendered.
 *
 * virtual-core learns the scroll element's size in exactly two ways: one
 * synchronous `offsetHeight` read when it first attaches to the element, then
 * ResizeObserver callbacks. With a 0 height it computes no range at all
 * (`calculateRange` requires `outerSize > 0`), and it only re-renders when a
 * size/scroll update CHANGES the range it last handed out (`maybeNotify` is
 * memoised on that range, and `getVirtualIndexes` overwrites its deps). So if
 * the list is measured while the window has no real size yet — a Linux window
 * created hidden and only sized when a tiling Wayland compositor (Hyprland /
 * Omarchy) maps it — and the update after that is missed or swallowed, the
 * list stays blank until something re-keys it: a different sidebar mode
 * remounts it, a new message changes the row count (Discord: Alex). Waiting
 * never helps, because nothing in an idle sidebar re-renders.
 *
 * The guard re-reads the element's real size and checks the DOM for rendered
 * rows after every render and on window resize / focus / visibility change /
 * pageshow plus a few settle ticks after attaching. A stale size is fed back
 * through the virtualizer's own rect callback; a size that is right but a
 * render that is still empty forces one re-render via `measure()` (once per
 * count/size, so a list that somehow stays empty cannot loop).
 */

type SelfHealingOptions<TScrollElement extends Element, TItemElement extends Element> = PartialKeys<
    VirtualizerOptions<TScrollElement, TItemElement>,
    'observeElementRect' | 'observeElementOffset' | 'scrollToFn'
>;

// Re-checks after attaching: covers a compositor that sizes the window a beat
// after the first layout without firing anything the page can listen to.
const SETTLE_CHECK_DELAYS_MS = [0, 250, 1000, 3000];

// eslint-disable-next-line @typescript-eslint/no-explicit-any
type AnyVirtualizer = Virtualizer<any, any>;

const healers = new WeakMap<AnyVirtualizer, () => void>();

function readRect(element: Element): Rect {
    const { offsetWidth, offsetHeight } = element as HTMLElement;
    return { width: offsetWidth, height: offsetHeight };
}

function createHealer(instance: AnyVirtualizer, element: Element, onRect: (rect: Rect) => void) {
    let healedKey: string | null = null;
    return () => {
        if (instance.scrollElement !== element || !element.isConnected) return;
        const rect = readRect(element);
        const known = instance.scrollRect;
        if (!known || known.width !== rect.width || known.height !== rect.height) {
            // Same path as a ResizeObserver delivery: updates scrollRect and
            // re-renders if the visible range changed.
            onRect(rect);
        }
        const size = instance.options.horizontal ? rect.width : rect.height;
        if (instance.options.count === 0 || size <= 0) return;
        if (element.querySelector(`[${instance.options.indexAttribute}]`)) {
            healedKey = null;
            return;
        }
        const key = `${instance.options.count}:${rect.width}x${rect.height}`;
        if (healedKey === key) return;
        healedKey = key;
        instance.measure();
    };
}

/** `observeElementRect` that also re-validates on window/visibility events and a few settle ticks. */
export function observeElementRectWithRecovery<TScrollElement extends Element, TItemElement extends Element>(
    instance: Virtualizer<TScrollElement, TItemElement>,
    cb: (rect: Rect) => void
) {
    const unobserve = observeElementRect(instance, cb);
    const element = instance.scrollElement;
    const targetWindow = instance.targetWindow;
    if (!element || !targetWindow) return unobserve;

    const heal = createHealer(instance as AnyVirtualizer, element, cb);
    healers.set(instance as AnyVirtualizer, heal);

    const doc = targetWindow.document;
    const timers = SETTLE_CHECK_DELAYS_MS.map(ms => targetWindow.setTimeout(heal, ms));
    targetWindow.addEventListener('resize', heal);
    targetWindow.addEventListener('focus', heal);
    targetWindow.addEventListener('pageshow', heal);
    doc.addEventListener('visibilitychange', heal);

    return () => {
        unobserve?.();
        timers.forEach(timer => targetWindow.clearTimeout(timer));
        targetWindow.removeEventListener('resize', heal);
        targetWindow.removeEventListener('focus', heal);
        targetWindow.removeEventListener('pageshow', heal);
        doc.removeEventListener('visibilitychange', heal);
        if (healers.get(instance as AnyVirtualizer) === heal) healers.delete(instance as AnyVirtualizer);
    };
}

export function useSelfHealingVirtualizer<TScrollElement extends Element, TItemElement extends Element>(
    options: SelfHealingOptions<TScrollElement, TItemElement>
): Virtualizer<TScrollElement, TItemElement> {
    const virtualizer = useVirtualizer<TScrollElement, TItemElement>({
        observeElementRect: observeElementRectWithRecovery,
        ...options,
    });

    // After every commit (passive, so it reads an already-settled layout):
    // any re-render is a chance to notice a stale size or an empty render.
    useEffect(() => {
        healers.get(virtualizer)?.();
    });

    return virtualizer;
}
