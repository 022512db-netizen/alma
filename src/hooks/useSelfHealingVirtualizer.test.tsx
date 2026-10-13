// @vitest-environment jsdom
import { act, useRef } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { useVirtualizer, type Virtualizer } from '@tanstack/react-virtual';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import { useSelfHealingVirtualizer } from './useSelfHealingVirtualizer';

// jsdom has no layout and no ResizeObserver, which is exactly the failure
// being modelled: the scroll element is measured once at mount (0 tall — the
// window is not sized yet) and no resize notification ever follows.
let viewportHeight = 0;
let container: HTMLDivElement;
let root: Root;
let latest: Virtualizer<HTMLDivElement, Element> | null = null;

beforeEach(() => {
    Object.assign(globalThis, { IS_REACT_ACT_ENVIRONMENT: true });
    viewportHeight = 0;
    vi.spyOn(HTMLElement.prototype, 'offsetHeight', 'get').mockImplementation(function (this: HTMLElement) {
        return this.dataset.scroller ? viewportHeight : 0;
    });
    vi.spyOn(HTMLElement.prototype, 'offsetWidth', 'get').mockImplementation(function (this: HTMLElement) {
        return this.dataset.scroller ? 240 : 0;
    });
    container = document.createElement('div');
    document.body.appendChild(container);
    root = createRoot(container);
});

afterEach(async () => {
    await act(() => root.unmount());
    container.remove();
    latest = null;
    vi.useRealTimers();
    vi.restoreAllMocks();
});

function List({ count, heal }: { count: number; heal: boolean }) {
    const ref = useRef<HTMLDivElement>(null);
    const options = { count, getScrollElement: () => ref.current, estimateSize: () => 40, overscan: 2 };
    // eslint-disable-next-line react-hooks/rules-of-hooks -- `heal` is fixed per mount in these tests
    const virtualizer = heal ? useSelfHealingVirtualizer<HTMLDivElement, Element>(options) : useVirtualizer<HTMLDivElement, Element>(options);
    latest = virtualizer;
    return (
        <div ref={ref} data-scroller="1">
            <div style={{ height: virtualizer.getTotalSize(), position: 'relative' }}>
                {virtualizer.getVirtualItems().map(item => (
                    <div key={item.key} data-index={item.index} className="row" />
                ))}
            </div>
        </div>
    );
}

const rowCount = () => container.querySelectorAll('.row').length;

it('plain useVirtualizer stays blank after a 0-height mount when no resize notification arrives', async () => {
    await act(() => root.render(<List count={50} heal={false} />));
    expect(rowCount()).toBe(0);
    viewportHeight = 400;
    await act(() => window.dispatchEvent(new Event('resize')));
    expect(rowCount()).toBe(0);
});

it('fills in once the window is resized after a 0-height mount', async () => {
    await act(() => root.render(<List count={50} heal />));
    expect(rowCount()).toBe(0);
    viewportHeight = 400;
    await act(() => window.dispatchEvent(new Event('resize')));
    expect(rowCount()).toBeGreaterThan(0);
});

it('fills in from the settle checks even if no event fires', async () => {
    vi.useFakeTimers();
    await act(() => root.render(<List count={50} heal />));
    expect(rowCount()).toBe(0);
    viewportHeight = 400;
    await act(() => vi.advanceTimersByTime(3000));
    expect(rowCount()).toBeGreaterThan(0);
});

it('re-renders a list whose size is known but whose committed render is empty', async () => {
    await act(() => root.render(<List count={50} heal />));
    expect(rowCount()).toBe(0);
    // The virtualizer learns the real size and hands its range to an
    // out-of-render reader (ProjectSidebar's sticky header does this), so its
    // own change detection thinks the UI already shows that range.
    viewportHeight = 400;
    const virtualizer = latest!;
    virtualizer.scrollRect = { width: 240, height: 400 };
    expect(virtualizer.getVirtualItems().length).toBeGreaterThan(0);
    expect(rowCount()).toBe(0);
    await act(() => window.dispatchEvent(new Event('focus')));
    expect(rowCount()).toBeGreaterThan(0);
});

it('re-checks on any re-render, e.g. when the row count changes', async () => {
    await act(() => root.render(<List count={50} heal />));
    expect(rowCount()).toBe(0);
    viewportHeight = 400;
    await act(() => root.render(<List count={51} heal />));
    expect(rowCount()).toBeGreaterThan(0);
});
