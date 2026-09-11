/** @vitest-environment jsdom */

import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

const { getPresentationPreview, getPresentationModel } = vi.hoisted(() => ({
    getPresentationPreview: vi.fn(),
    getPresentationModel: vi.fn(),
}));

vi.mock('@/hooks', () => ({ useTheme: () => ({ effectiveTheme: 'dark' }) }));
vi.mock('@/services/workspaceApiClient', () => ({
    workspaceApiClient: { getPresentationPreview, getPresentationModel },
}));

import { presentationRegionFromClientPoints } from '@/lib/presentationRegionSelection';
import { PptxPreview } from './PptxPreview';

function deferred<T>() {
    let resolve!: (value: T) => void;
    const promise = new Promise<T>(done => {
        resolve = done;
    });
    return { promise, resolve };
}

function pointerEvent(type: string, x: number, y: number, pointerId = 1) {
    const event = new MouseEvent(type, { bubbles: true, cancelable: true, clientX: x, clientY: y, button: 0 });
    Object.defineProperty(event, 'pointerId', { value: pointerId });
    return event;
}

const model = {
    id: 'deck-1',
    revision: 2,
    title: 'Deck',
    layout: 'wide' as const,
    statePath: '.alma/presentations/deck-1/presentation.json',
    slides: [
        { id: 'one', index: 0, elements: [] },
        {
            id: 'two',
            index: 1,
            elements: [
                { id: 'background', type: 'image', label: 'Full-slide background', x: 0, y: 0, w: 13.333, h: 7.5, zIndex: 2 },
                { id: 'title', type: 'text', label: 'Title', x: 1, y: 1, w: 5, h: 1, zIndex: 1 },
                {
                    id: 'revenue::series-0::point-5',
                    type: 'chart-point',
                    label: 'Revenue · 2026Q3: 45.8',
                    x: 7.4,
                    y: 2.1,
                    w: 0.7,
                    h: 3.2,
                    zIndex: 3,
                    parentElementId: 'revenue',
                    chartPoint: {
                        chartElementId: 'revenue',
                        seriesIndex: 0,
                        pointIndex: 5,
                        seriesName: 'Revenue',
                        category: '2026Q3',
                        value: 45.8,
                        seriesColor: '16171A',
                        pointColor: null,
                    },
                },
            ],
        },
    ],
};

describe('presentation region coordinates', () => {
    it('normalizes reverse drags and clamps them to the slide', () => {
        expect(presentationRegionFromClientPoints({ left: 100, top: 50, width: 1000, height: 500 }, { x: 900, y: 450 }, { x: 0, y: 0 }, 10, 7.5)).toEqual({
            x: 0,
            y: 0,
            width: 8,
            height: 6,
        });
    });
});

describe('PptxPreview live checkpoints', () => {
    let host: HTMLDivElement;
    let root: Root;

    beforeEach(() => {
        vi.clearAllMocks();
        vi.stubGlobal('IS_REACT_ACT_ENVIRONMENT', true);
        vi.stubGlobal(
            'ResizeObserver',
            class {
                observe() {}
                disconnect() {}
            }
        );
        host = document.createElement('div');
        document.body.appendChild(host);
        root = createRoot(host);
    });

    afterEach(async () => {
        await act(async () => root.unmount());
        host.remove();
        vi.unstubAllGlobals();
    });

    it('keeps the previous rendered frame visible while the next revision loads', async () => {
        const nextPreview = deferred<{ slideUrls: string[]; slideCount: number; width: number; height: number; cacheHit: boolean }>();
        getPresentationPreview
            .mockResolvedValueOnce({ slideUrls: ['old-slide.png'], slideCount: 1, width: 1280, height: 720, cacheHit: false })
            .mockReturnValueOnce(nextPreview.promise);
        getPresentationModel.mockResolvedValue(model);

        await act(async () => {
            root.render(<PptxPreview src="deck.pptx" filePath="deck.pptx" workspaceId="ws-1" isExternal={false} revision={1} />);
        });
        await act(async () => Promise.resolve());
        expect(host.querySelector<HTMLImageElement>('img[alt="Slide 1"]')?.getAttribute('src')).toBe('old-slide.png');
        const firstRequestSignal = getPresentationPreview.mock.calls[0]?.[1] as AbortSignal;
        expect(firstRequestSignal.aborted).toBe(false);

        await act(async () => {
            root.render(<PptxPreview src="deck.pptx" filePath="deck.pptx" workspaceId="ws-1" isExternal={false} revision={2} />);
        });
        expect(firstRequestSignal.aborted).toBe(true);
        expect(host.querySelector<HTMLImageElement>('img[alt="Slide 1"]')?.getAttribute('src')).toBe('old-slide.png');

        await act(async () => {
            nextPreview.resolve({ slideUrls: ['new-slide.png'], slideCount: 1, width: 1280, height: 720, cacheHit: false });
            await nextPreview.promise;
        });
        expect(host.querySelector<HTMLImageElement>('img[alt="Slide 1"]')?.getAttribute('src')).toBe('new-slide.png');
    });

    it('follows the slide identified by a completed checkpoint', async () => {
        getPresentationPreview.mockResolvedValue({ slideUrls: ['one.png', 'two.png'], slideCount: 2, width: 1280, height: 720, cacheHit: false });
        getPresentationModel.mockResolvedValue(model);

        await act(async () => {
            root.render(
                <PptxPreview
                    src="deck.pptx"
                    filePath="deck.pptx"
                    workspaceId="ws-1"
                    isExternal={false}
                    revision={2}
                    progress={{ presentationId: 'deck-1', outputPath: 'deck.pptx', revision: 2, slideId: 'two', slideCount: 2 }}
                />
            );
        });
        await act(async () => Promise.resolve());

        expect(host.querySelector('img[alt="Slide 2"]')).not.toBeNull();
        expect(host.textContent).toContain('2 / 2');
    });

    it('refreshes only the checkpoint slide and keeps unchanged page bitmaps', async () => {
        getPresentationPreview
            .mockResolvedValueOnce({ slideUrls: ['old-one.png', 'old-two.png'], slideCount: 2, width: 1280, height: 720, cacheHit: false })
            .mockResolvedValueOnce({ slideUrls: ['new-two.png'], slideCount: 2, width: 1280, height: 720, cacheHit: false });
        getPresentationModel.mockResolvedValue(model);

        await act(async () => {
            root.render(<PptxPreview src="deck.pptx" filePath="deck.pptx" workspaceId="ws-1" isExternal={false} revision={1} />);
        });
        await act(async () => Promise.resolve());

        await act(async () => {
            root.render(
                <PptxPreview
                    src="deck.pptx"
                    filePath="deck.pptx"
                    workspaceId="ws-1"
                    isExternal={false}
                    revision={2}
                    progress={{ presentationId: 'deck-1', outputPath: 'deck.pptx', revision: 2, slideId: 'two', slideCount: 2 }}
                />
            );
        });
        await act(async () => Promise.resolve());

        expect(getPresentationPreview).toHaveBeenLastCalledWith(
            expect.objectContaining({ slideIndex: 1, previewSessionId: expect.any(String) }),
            expect.objectContaining({ aborted: false })
        );
        expect(host.querySelector<HTMLImageElement>('img[alt="Slide 2"]')?.getAttribute('src')).toBe('new-two.png');
        await act(async () => {
            host.querySelectorAll<HTMLButtonElement>('button')[host.querySelectorAll('button').length - 2]?.click();
        });
        expect(host.querySelector<HTMLImageElement>('img[alt="Slide 1"]')?.getAttribute('src')).toBe('old-one.png');
    });

    it('exposes every structured layer even when a full-slide element covers another element', async () => {
        getPresentationPreview.mockResolvedValue({ slideUrls: ['one.png', 'two.png'], slideCount: 2, width: 1280, height: 720, cacheHit: false });
        getPresentationModel.mockResolvedValue(model);

        await act(async () => {
            root.render(
                <PptxPreview
                    src="deck.pptx"
                    filePath="deck.pptx"
                    workspaceId="ws-1"
                    isExternal={false}
                    revision={2}
                    progress={{ presentationId: 'deck-1', outputPath: 'deck.pptx', revision: 2, slideId: 'two', slideCount: 2 }}
                />
            );
        });
        await act(async () => Promise.resolve());

        await act(async () => {
            host.querySelector<HTMLButtonElement>('button[title="Click an element or drag any area, then ask Alma to change it"]')?.click();
        });
        await act(async () => {
            host.querySelector<HTMLButtonElement>('button[title="Choose any element, including layers hidden behind other elements"]')?.click();
        });

        expect(host.textContent).toContain('Slide 2 layers');
        expect(host.textContent).toContain('Full-slide background');
        expect(host.textContent).toContain('Title');
    });

    it('marquee-selects a freeform region without breaking the next element click', async () => {
        getPresentationPreview.mockResolvedValue({ slideUrls: ['one.png', 'two.png'], slideCount: 2, width: 1280, height: 720, cacheHit: false });
        getPresentationModel.mockResolvedValue(model);

        await act(async () => {
            root.render(
                <PptxPreview
                    src="deck.pptx"
                    filePath="deck.pptx"
                    workspaceId="ws-1"
                    isExternal={false}
                    revision={2}
                    progress={{ presentationId: 'deck-1', outputPath: 'deck.pptx', revision: 2, slideId: 'two', slideCount: 2 }}
                />
            );
        });
        await act(async () => Promise.resolve());
        await act(async () => {
            host.querySelector<HTMLButtonElement>('button[title="Click an element or drag any area, then ask Alma to change it"]')?.click();
        });

        const overlay = host.querySelector<HTMLDivElement>('[aria-label="Editable elements and regions on slide 2"]')!;
        vi.spyOn(overlay, 'getBoundingClientRect').mockReturnValue({
            left: 100,
            top: 50,
            width: 1000,
            height: 500,
            right: 1100,
            bottom: 550,
            x: 100,
            y: 50,
            toJSON: () => ({}),
        });
        Object.assign(overlay, {
            setPointerCapture: vi.fn(),
            hasPointerCapture: vi.fn(() => true),
            releasePointerCapture: vi.fn(),
        });

        await act(async () => {
            overlay.dispatchEvent(pointerEvent('pointerdown', 200, 100));
            overlay.dispatchEvent(pointerEvent('pointermove', 600, 350));
            overlay.dispatchEvent(pointerEvent('pointerup', 600, 350));
        });

        expect(host.querySelector('[aria-label="Selected slide region"]')).not.toBeNull();
        expect(host.querySelector('textarea[placeholder="Describe what to change in this area…"]')).not.toBeNull();

        await act(async () => new Promise(resolve => setTimeout(resolve, 0)));
        await act(async () => {
            host.querySelector<HTMLButtonElement>('button[aria-label="Select text Title"]')?.click();
        });
        expect(host.querySelector('textarea[placeholder="Describe what to change…"]')).not.toBeNull();
    });

    it('selects a single chart data point instead of the entire chart series', async () => {
        getPresentationPreview.mockResolvedValue({ slideUrls: ['one.png', 'two.png'], slideCount: 2, width: 1280, height: 720, cacheHit: false });
        getPresentationModel.mockResolvedValue(model);

        await act(async () => {
            root.render(
                <PptxPreview
                    src="deck.pptx"
                    filePath="deck.pptx"
                    workspaceId="ws-1"
                    isExternal={false}
                    revision={2}
                    progress={{ presentationId: 'deck-1', outputPath: 'deck.pptx', revision: 2, slideId: 'two', slideCount: 2 }}
                />
            );
        });
        await act(async () => Promise.resolve());
        await act(async () => {
            host.querySelector<HTMLButtonElement>('button[title="Click an element or drag any area, then ask Alma to change it"]')?.click();
        });
        await act(async () => {
            host.querySelector<HTMLButtonElement>('button[aria-label="Select chart-point Revenue · 2026Q3: 45.8"]')?.click();
        });

        expect(host.textContent).toContain('Slide 2 · Revenue · 2026Q3');
    });

    it('renders a working presentation workspace without placeholder editor controls', async () => {
        getPresentationPreview.mockResolvedValue({ slideUrls: ['one.png', 'two.png'], slideCount: 2, width: 1280, height: 720, cacheHit: false });
        getPresentationModel.mockResolvedValue(model);

        await act(async () => {
            root.render(
                <PptxPreview
                    src="deck.pptx"
                    filePath="outputs/quarterly-review.pptx"
                    workspaceId="ws-1"
                    isExternal={false}
                    revision={2}
                    progress={{ presentationId: 'deck-1', outputPath: 'outputs/quarterly-review.pptx', revision: 2, slideId: 'two', slideCount: 2 }}
                    isGenerating
                />
            );
        });
        await act(async () => Promise.resolve());

        expect(host.textContent).toContain('quarterly-review.pptx');
        expect(host.textContent).not.toContain('Home');
        expect(host.textContent).not.toContain('Insert');
        expect(host.textContent).not.toContain('Beautify');
        expect(host.querySelector('button[title^="Undo becomes available"]')).toBeNull();
        expect(host.querySelector('button[title^="Redo becomes available"]')).toBeNull();
        expect(host.textContent).toContain('Page 2 / 2');
        expect(host.querySelectorAll('img[alt$="thumbnail"]')).toHaveLength(2);
        expect(host.querySelector('button[aria-label="Zoom in"]')).not.toBeNull();

        await act(async () => {
            host.querySelector<HTMLButtonElement>('button[aria-label="Open slide 1"]')?.click();
        });
        expect(host.querySelector('img[alt="Slide 1"]')).not.toBeNull();
        expect(host.textContent).toContain('Page 1 / 2');
    });

    it('keeps the editor workspace visible while the first generated preview is still loading', async () => {
        const preview = deferred<{ slideUrls: string[]; slideCount: number; width: number; height: number; cacheHit: boolean }>();
        getPresentationPreview.mockReturnValue(preview.promise);
        getPresentationModel.mockResolvedValue(model);

        await act(async () => {
            root.render(
                <PptxPreview
                    src="deck.pptx"
                    filePath="outputs/live-deck.pptx"
                    workspaceId="ws-1"
                    isExternal={false}
                    progress={{ presentationId: 'deck-1', outputPath: 'outputs/live-deck.pptx', revision: 1, slideId: 'one', slideCount: 1 }}
                    isGenerating
                />
            );
        });

        expect(host.textContent).toContain('live-deck.pptx');
        expect(host.textContent).not.toContain('Home');
        expect(host.textContent).toContain('Preparing presentation…');
        expect(host.textContent).toContain('0 pages ready');
    });
});
