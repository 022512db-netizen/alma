import { memo, useState, useEffect, useCallback, useId, useRef, type PointerEvent as ReactPointerEvent } from 'react';
import { useAtomValue, useSetAtom } from 'jotai';
import { Loader2, ChevronLeft, ChevronRight, Layers3, MousePointer2, Send, X } from 'lucide-react';
import { useTheme } from '@/hooks';
import { cn } from '@/lib/utils';
import { workspaceApiClient, type PresentationElementModel, type PresentationModel } from '@/services/workspaceApiClient';
import type { PresentationToolProgress } from '@/lib/presentationToolProgress';
import { makePendingElementPick, pendingElementPickAtom, previewHighlightAtom } from '@/atoms/elementPick';
import { presentationRegionFromClientPoints, type PresentationRegion } from '@/lib/presentationRegionSelection';
import {
    assertPptxFallbackActive,
    assertSafePptxFallbackArchive,
    assertSafePptxXml,
    MAX_PPTX_FALLBACK_MEDIA_BYTES,
    MAX_PPTX_FALLBACK_SLIDES,
    PPTX_FALLBACK_FETCH_TIMEOUT_MS,
} from './pptxPreviewSafety';

// Virtual canvas dimensions - slide is always rendered at this size then scaled
const VIRTUAL_WIDTH = 960;
const VIRTUAL_HEIGHT = 540;
const REGION_DRAG_THRESHOLD_PX = 4;

interface ClientPoint {
    x: number;
    y: number;
}

interface PptxPreviewProps {
    src: string;
    filePath: string;
    workspaceId?: string;
    isExternal: boolean;
    revision?: number;
    progress?: PresentationToolProgress | null;
    isGenerating?: boolean;
}

interface TextRun {
    text: string;
    bold?: boolean;
    italic?: boolean;
    fontSize?: number;
}

interface SlideParagraph {
    runs: TextRun[];
    alignment?: string;
    isBullet?: boolean;
    level?: number;
}

interface SlideShape {
    paragraphs: SlideParagraph[];
    isTitle?: boolean;
    isSubtitle?: boolean;
}

interface SlideData {
    shapes: SlideShape[];
    images: string[];
}

interface ParsedPresentation {
    slides: SlideData[];
    objectUrls: string[];
}

const NS_A = 'http://schemas.openxmlformats.org/drawingml/2006/main';
const NS_P = 'http://schemas.openxmlformats.org/presentationml/2006/main';
const NS_R = 'http://schemas.openxmlformats.org/officeDocument/2006/relationships';

const yieldToRenderer = () => new Promise<void>(resolve => setTimeout(resolve, 0));

function extractParagraphs(txBody: Element): SlideParagraph[] {
    const paragraphs: SlideParagraph[] = [];
    const pElements = txBody.getElementsByTagNameNS(NS_A, 'p');

    for (let j = 0; j < pElements.length; j++) {
        const p = pElements[j];
        const runs: TextRun[] = [];

        // Extract text runs
        const rElements = p.getElementsByTagNameNS(NS_A, 'r');
        for (let k = 0; k < rElements.length; k++) {
            const r = rElements[k];
            const t = r.getElementsByTagNameNS(NS_A, 't')[0];
            if (!t) continue;

            const rPr = r.getElementsByTagNameNS(NS_A, 'rPr')[0];
            runs.push({
                text: t.textContent || '',
                bold: rPr?.getAttribute('b') === '1',
                italic: rPr?.getAttribute('i') === '1',
                fontSize: rPr?.getAttribute('sz') ? parseInt(rPr.getAttribute('sz')!) / 100 : undefined,
            });
        }

        // Also extract field text (slide numbers, dates)
        const fldElements = p.getElementsByTagNameNS(NS_A, 'fld');
        for (let k = 0; k < fldElements.length; k++) {
            const t = fldElements[k].getElementsByTagNameNS(NS_A, 't')[0];
            if (t) runs.push({ text: t.textContent || '' });
        }

        if (runs.length === 0) continue;

        // Check paragraph properties
        const pPr = Array.from(p.children).find(c => c.localName === 'pPr');
        const alignment = pPr?.getAttribute('algn') || undefined;
        const level = pPr ? parseInt(pPr.getAttribute('lvl') || '0') : 0;

        let isBullet = false;
        if (pPr) {
            const hasBuChar = pPr.getElementsByTagNameNS(NS_A, 'buChar').length > 0;
            const hasBuAutoNum = pPr.getElementsByTagNameNS(NS_A, 'buAutoNum').length > 0;
            const hasBuNone = pPr.getElementsByTagNameNS(NS_A, 'buNone').length > 0;
            isBullet = hasBuChar || hasBuAutoNum || (level > 0 && !hasBuNone);
        }

        paragraphs.push({ runs, alignment, isBullet, level });
    }

    return paragraphs;
}

async function parsePptx(arrayBuffer: ArrayBuffer, isCancelled: () => boolean): Promise<ParsedPresentation> {
    assertSafePptxFallbackArchive(arrayBuffer.byteLength);
    const startedAt = Date.now();
    const assertActive = () => assertPptxFallbackActive(startedAt, isCancelled());
    assertActive();
    const JSZip = (await import('jszip')).default;
    const zip = await JSZip.loadAsync(arrayBuffer);
    assertActive();

    // Find and sort slide files
    const slideFiles = Object.keys(zip.files)
        .filter(name => /^ppt\/slides\/slide\d+\.xml$/.test(name))
        .sort((a, b) => {
            const numA = parseInt(a.match(/slide(\d+)/)?.[1] || '0');
            const numB = parseInt(b.match(/slide(\d+)/)?.[1] || '0');
            return numA - numB;
        });

    if (slideFiles.length === 0) {
        throw new Error('No slides found in presentation');
    }
    if (slideFiles.length > MAX_PPTX_FALLBACK_SLIDES) throw new Error(`Presentation has too many slides (${slideFiles.length})`);

    // Media is loaded only when a slide references it. Blob URLs avoid the old
    // byte-by-byte string concatenation + base64 copy, which multiplied memory
    // and blocked the renderer for large decks.
    const mediaCache = new Map<string, string>();
    const objectUrls: string[] = [];
    let decompressedMediaBytes = 0;
    const resolveMedia = async (mediaPath: string): Promise<string | undefined> => {
        const normalized = mediaPath.startsWith('ppt/') ? mediaPath : `ppt/${mediaPath}`;
        const cached = mediaCache.get(normalized);
        if (cached) return cached;
        const entry = zip.files[normalized];
        if (!entry) return undefined;
        const blob = await entry.async('blob');
        decompressedMediaBytes += blob.size;
        if (decompressedMediaBytes > MAX_PPTX_FALLBACK_MEDIA_BYTES) {
            throw new Error('Presentation media is too large to preview safely');
        }
        assertActive();
        const objectUrl = URL.createObjectURL(blob);
        objectUrls.push(objectUrl);
        mediaCache.set(normalized, objectUrl);
        return objectUrl;
    };

    // Parse slides
    const slides: SlideData[] = [];
    const domParser = new DOMParser();

    try {
        for (const slideFile of slideFiles) {
            assertActive();
            const xml = await zip.files[slideFile].async('text');
            assertSafePptxXml(xml, slideFile);
            const doc = domParser.parseFromString(xml, 'text/xml');

            // Load relationship file
            const slideNum = slideFile.match(/slide(\d+)/)?.[1] || '1';
            const relPath = `ppt/slides/_rels/slide${slideNum}.xml.rels`;
            const relMap = new Map<string, string>();

            if (zip.files[relPath]) {
                const relXml = await zip.files[relPath].async('text');
                assertSafePptxXml(relXml, relPath);
                const relDoc = domParser.parseFromString(relXml, 'text/xml');
                const rels = relDoc.getElementsByTagName('Relationship');
                for (let i = 0; i < rels.length; i++) {
                    const id = rels[i].getAttribute('Id') || '';
                    let target = rels[i].getAttribute('Target') || '';
                    target = target.replace(/^\.\.\//, '');
                    relMap.set(id, target);
                }
            }

            const shapes: SlideShape[] = [];
            const images: string[] = [];

            // Parse shape elements (p:sp)
            const spElements = doc.getElementsByTagNameNS(NS_P, 'sp');
            for (let i = 0; i < spElements.length; i++) {
                const sp = spElements[i];

                const ph = sp.getElementsByTagNameNS(NS_P, 'ph')[0];
                const phType = ph?.getAttribute('type') || '';
                const isTitle = phType === 'title' || phType === 'ctrTitle';
                const isSubtitle = phType === 'subTitle';

                const txBody = sp.getElementsByTagNameNS(NS_P, 'txBody')[0];
                if (!txBody) continue;

                const paragraphs = extractParagraphs(txBody);
                if (paragraphs.length > 0) {
                    shapes.push({ paragraphs, isTitle, isSubtitle });
                }
            }

            // Parse picture elements (p:pic)
            const picElements = doc.getElementsByTagNameNS(NS_P, 'pic');
            for (let i = 0; i < picElements.length; i++) {
                const blip = picElements[i].getElementsByTagNameNS(NS_A, 'blip')[0];
                if (!blip) continue;

                const embedId = blip.getAttributeNS(NS_R, 'embed') || blip.getAttribute('r:embed');
                if (!embedId) continue;

                const mediaPath = relMap.get(embedId);
                if (!mediaPath) continue;

                const imageUrl = await resolveMedia(mediaPath);
                if (imageUrl) images.push(imageUrl);
            }

            slides.push({ shapes, images });
            // Parsing XML and inflating media are CPU-heavy. Yield between slides so
            // pointer/paint work and chat streaming remain responsive.
            await yieldToRenderer();
            assertActive();
        }
    } catch (error) {
        for (const objectUrl of objectUrls) URL.revokeObjectURL(objectUrl);
        throw error;
    }

    return { slides, objectUrls };
}

export const PptxPreview = memo(function PptxPreview({ src, filePath, workspaceId, isExternal, revision, progress, isGenerating }: PptxPreviewProps) {
    const previewSessionId = useId();
    const [slides, setSlides] = useState<SlideData[]>([]);
    const [renderedSlides, setRenderedSlides] = useState<string[]>([]);
    const [presentationModel, setPresentationModel] = useState<PresentationModel | null>(null);
    const [currentSlide, setCurrentSlide] = useState(0);
    const [isLoading, setIsLoading] = useState(true);
    const [isRefreshing, setIsRefreshing] = useState(false);
    const [error, setError] = useState<string | null>(null);
    const [isDesignMode, setIsDesignMode] = useState(false);
    const [showLayers, setShowLayers] = useState(false);
    const [selectedElement, setSelectedElement] = useState<PresentationElementModel | null>(null);
    const [selectedRegion, setSelectedRegion] = useState<PresentationRegion | null>(null);
    const [editRequest, setEditRequest] = useState('');
    const { effectiveTheme } = useTheme();
    const containerRef = useRef<HTMLDivElement>(null);
    const marqueeRef = useRef<HTMLDivElement>(null);
    const regionDragRef = useRef<{
        pointerId: number;
        bounds: Pick<DOMRect, 'left' | 'top' | 'width' | 'height'>;
        start: ClientPoint;
        didDrag: boolean;
        latestRegion: PresentationRegion | null;
    } | null>(null);
    const suppressNextClickRef = useRef(false);
    const renderedSlidesRef = useRef<string[]>([]);
    const fallbackSlidesRef = useRef<SlideData[]>([]);
    const [scale, setScale] = useState(0);
    const setPendingElementPick = useSetAtom(pendingElementPickAtom);
    const previewHighlight = useAtomValue(previewHighlightAtom);

    renderedSlidesRef.current = renderedSlides;
    fallbackSlidesRef.current = slides;

    // Measure container and compute scale to fit the virtual slide.
    // Depends on isLoading because the container div is only mounted after loading finishes.
    useEffect(() => {
        const container = containerRef.current;
        if (!container) return;

        const observer = new ResizeObserver(entries => {
            const { width, height } = entries[0].contentRect;
            const padding = 32;
            const availW = width - padding;
            const availH = height - padding;
            if (availW <= 0 || availH <= 0) return;
            setScale(Math.min(availW / VIRTUAL_WIDTH, availH / VIRTUAL_HEIGHT, 2));
        });

        observer.observe(container);
        return () => observer.disconnect();
    }, [isLoading]);

    useEffect(() => {
        let mounted = true;
        let objectUrls: string[] = [];
        const controller = new AbortController();

        const load = async () => {
            const hasRenderedPreview = renderedSlidesRef.current.length > 0;
            const hasExistingPreview = hasRenderedPreview || fallbackSlidesRef.current.length > 0;
            const modelPromise = workspaceId
                ? workspaceApiClient
                      .getPresentationModel({ workspaceId, filePath, isExternal, presentationId: progress?.presentationId }, controller.signal)
                      .catch(modelError => {
                          if (controller.signal.aborted) return null;
                          console.warn('[PptxPreview] Structured presentation model unavailable', modelError);
                          return null;
                      })
                : Promise.resolve(null);
            try {
                if (hasExistingPreview) setIsRefreshing(true);
                else setIsLoading(true);
                setError(null);

                try {
                    // A presentation checkpoint tells us exactly which slide
                    // changed. Keep every existing bitmap on screen and only
                    // rasterize that page; initial/final loads still render the
                    // complete deck.
                    const checkpointModel = hasRenderedPreview && progress?.slideId ? await modelPromise : null;
                    const checkpointSlideIndex = checkpointModel?.slides.findIndex(item => item.id === progress?.slideId) ?? -1;
                    const targetedSlideIndex = checkpointSlideIndex >= 0 ? checkpointSlideIndex : undefined;
                    const preview = await workspaceApiClient.getPresentationPreview(
                        {
                            workspaceId,
                            filePath,
                            isExternal,
                            slideIndex: targetedSlideIndex,
                            previewSessionId,
                        },
                        controller.signal
                    );
                    if (mounted) {
                        const model = checkpointModel ?? (await modelPromise);
                        setSlides([]);
                        if (targetedSlideIndex !== undefined && preview.slideUrls[0]) {
                            setRenderedSlides(previous =>
                                Array.from({ length: preview.slideCount }, (_, index) =>
                                    index === targetedSlideIndex ? preview.slideUrls[0] : (previous[index] ?? '')
                                )
                            );
                        } else {
                            setRenderedSlides(preview.slideUrls);
                        }
                        setPresentationModel(model);
                        setCurrentSlide(previous => {
                            const changedIndex = targetedSlideIndex ?? (progress?.slideId ? model?.slides.findIndex(item => item.id === progress.slideId) : -1);
                            return changedIndex !== undefined && changedIndex >= 0 ? changedIndex : Math.min(previous, preview.slideUrls.length - 1);
                        });
                        setIsLoading(false);
                        setIsRefreshing(false);
                    }
                    return;
                } catch (previewError) {
                    const status = (previewError as { status?: number })?.status;
                    // Local Electron previews run in a worker/process with hard
                    // memory and time limits. Do not turn a renderer timeout or
                    // install into synchronous work on the UI thread. Remote
                    // workspaces (422) and web builds retain a tightly bounded
                    // lightweight fallback.
                    const canUseFallback = status === 422 || typeof window === 'undefined' || !window.apiServer;
                    if (!canUseFallback) throw previewError;
                    console.warn('[PptxPreview] Authoritative preview unavailable; using bounded OOXML fallback', previewError);
                }

                const fetchTimer = setTimeout(() => controller.abort('Presentation download timed out'), PPTX_FALLBACK_FETCH_TIMEOUT_MS);
                let arrayBuffer: ArrayBuffer;
                try {
                    const response = await fetch(src, { signal: controller.signal });
                    if (!response.ok) throw new Error('Failed to fetch presentation');
                    arrayBuffer = await response.arrayBuffer();
                } finally {
                    clearTimeout(fetchTimer);
                }
                assertSafePptxFallbackArchive(arrayBuffer.byteLength);
                const parsed = await parsePptx(arrayBuffer, () => !mounted || controller.signal.aborted);
                objectUrls = parsed.objectUrls;

                if (mounted) {
                    const model = await modelPromise;
                    setSlides(parsed.slides);
                    setRenderedSlides([]);
                    setPresentationModel(model);
                    setCurrentSlide(previous => {
                        const changedIndex = progress?.slideId ? model?.slides.findIndex(item => item.id === progress.slideId) : -1;
                        return changedIndex !== undefined && changedIndex >= 0 ? changedIndex : Math.min(previous, parsed.slides.length - 1);
                    });
                    setIsLoading(false);
                    setIsRefreshing(false);
                }
            } catch (err) {
                if (mounted) {
                    if (!hasExistingPreview) setError(err instanceof Error ? err.message : 'Failed to load presentation');
                    else console.warn('[PptxPreview] Keeping previous preview after refresh failure', err);
                    setIsLoading(false);
                    setIsRefreshing(false);
                }
            }
        };

        load();
        return () => {
            mounted = false;
            controller.abort();
            for (const objectUrl of objectUrls) URL.revokeObjectURL(objectUrl);
        };
    }, [filePath, isExternal, previewSessionId, progress?.presentationId, progress?.slideId, revision, src, workspaceId]);

    const totalSlides = renderedSlides.length || slides.length;

    // Keyboard navigation
    const handleKeyDown = useCallback(
        (e: KeyboardEvent) => {
            if (e.target instanceof HTMLInputElement || e.target instanceof HTMLTextAreaElement) return;
            if (e.key === 'Escape' && isDesignMode) {
                setSelectedElement(null);
                setSelectedRegion(null);
                setEditRequest('');
                setIsDesignMode(false);
                return;
            }
            if (e.key === 'ArrowRight' || e.key === 'ArrowDown') {
                setCurrentSlide(prev => Math.min(totalSlides - 1, prev + 1));
            } else if (e.key === 'ArrowLeft' || e.key === 'ArrowUp') {
                setCurrentSlide(prev => Math.max(0, prev - 1));
            }
        },
        [isDesignMode, totalSlides]
    );

    useEffect(() => {
        window.addEventListener('keydown', handleKeyDown);
        return () => window.removeEventListener('keydown', handleKeyDown);
    }, [handleKeyDown]);

    useEffect(() => {
        setSelectedElement(null);
        setSelectedRegion(null);
        setEditRequest('');
        setShowLayers(false);
    }, [currentSlide]);

    useEffect(() => {
        if (!previewHighlight || typeof previewHighlight !== 'object' || !('presentation' in previewHighlight)) return;
        if (previewHighlight.presentation.presentationId !== presentationModel?.id) return;
        const slideIndex = presentationModel.slides.findIndex(item => item.id === previewHighlight.presentation.slideId);
        if (slideIndex >= 0) setCurrentSlide(slideIndex);
    }, [presentationModel, previewHighlight]);

    const currentSlideModel = presentationModel?.slides[currentSlide];
    const slideWidthInches = presentationModel?.layout === 'standard' ? 10 : 13.333;
    const slideHeightInches = 7.5;
    const highlightedElementId =
        previewHighlight &&
        typeof previewHighlight === 'object' &&
        'presentation' in previewHighlight &&
        previewHighlight.presentation.presentationId === presentationModel?.id &&
        previewHighlight.presentation.slideId === currentSlideModel?.id
            ? previewHighlight.presentation.elementId
            : null;

    const highlightedRegion =
        previewHighlight &&
        typeof previewHighlight === 'object' &&
        'presentation' in previewHighlight &&
        previewHighlight.presentation.presentationId === presentationModel?.id &&
        previewHighlight.presentation.slideId === currentSlideModel?.id
            ? (previewHighlight.presentation.region ?? null)
            : null;

    const submitDesignEdit = useCallback(() => {
        const request = editRequest.trim();
        if (!request || (!selectedElement && !selectedRegion) || !presentationModel || !currentSlideModel) return;
        const item = selectedElement
            ? {
                  message: request,
                  element: {
                      kind: 'presentation' as const,
                      selector: `presentation://${presentationModel.id}/${currentSlideModel.id}/${selectedElement.id}`,
                      tag: selectedElement.type,
                      id: selectedElement.id,
                      text: selectedElement.label,
                      rect: { x: selectedElement.x, y: selectedElement.y, width: selectedElement.w, height: selectedElement.h },
                      presentation: selectedElement.chartPoint
                          ? {
                                target: 'chart-point' as const,
                                presentationId: presentationModel.id,
                                statePath: presentationModel.statePath,
                                revision: presentationModel.revision,
                                slideId: currentSlideModel.id,
                                slideNumber: currentSlide + 1,
                                pointId: selectedElement.id,
                                ...selectedElement.chartPoint,
                            }
                          : {
                                target: 'element' as const,
                                presentationId: presentationModel.id,
                                statePath: presentationModel.statePath,
                                revision: presentationModel.revision,
                                slideId: currentSlideModel.id,
                                slideNumber: currentSlide + 1,
                                elementId: selectedElement.id,
                                elementType: selectedElement.type,
                                label: selectedElement.label,
                            },
                  },
              }
            : {
                  message: request,
                  element: {
                      kind: 'presentation-region' as const,
                      selector: `presentation://${presentationModel.id}/${currentSlideModel.id}/region`,
                      tag: 'region',
                      rect: selectedRegion!,
                      presentation: {
                          target: 'region' as const,
                          presentationId: presentationModel.id,
                          statePath: presentationModel.statePath,
                          revision: presentationModel.revision,
                          slideId: currentSlideModel.id,
                          slideNumber: currentSlide + 1,
                          region: selectedRegion!,
                          intersectingElements: currentSlideModel.elements
                              .filter(element => !element.chartPoint)
                              .filter(
                                  element =>
                                      element.x < selectedRegion!.x + selectedRegion!.width &&
                                      element.x + element.w > selectedRegion!.x &&
                                      element.y < selectedRegion!.y + selectedRegion!.height &&
                                      element.y + element.h > selectedRegion!.y
                              )
                              .map(element => ({ id: element.id, type: element.type, label: element.label })),
                      },
                  },
              };
        setPendingElementPick(
            makePendingElementPick({
                workspaceId,
                title: presentationModel.title,
                items: [item],
            })
        );
        setSelectedElement(null);
        setSelectedRegion(null);
        setEditRequest('');
    }, [currentSlide, currentSlideModel, editRequest, presentationModel, selectedElement, selectedRegion, setPendingElementPick, workspaceId]);

    const hideMarquee = useCallback(() => {
        if (marqueeRef.current) marqueeRef.current.style.opacity = '0';
    }, []);

    const handleRegionPointerDown = useCallback((event: ReactPointerEvent<HTMLDivElement>) => {
        if (event.button !== 0) return;
        const bounds = event.currentTarget.getBoundingClientRect();
        const pointerId = event.pointerId;
        regionDragRef.current = {
            pointerId,
            bounds: { left: bounds.left, top: bounds.top, width: bounds.width, height: bounds.height },
            start: { x: event.clientX, y: event.clientY },
            didDrag: false,
            latestRegion: null,
        };
    }, []);

    const handleRegionPointerMove = useCallback(
        (event: ReactPointerEvent<HTMLDivElement>) => {
            const drag = regionDragRef.current;
            if (!drag || drag.pointerId !== event.pointerId) return;
            if (!drag.didDrag && Math.hypot(event.clientX - drag.start.x, event.clientY - drag.start.y) < REGION_DRAG_THRESHOLD_PX) return;
            if (!drag.didDrag) {
                drag.didDrag = true;
                event.currentTarget.setPointerCapture?.(event.pointerId);
                setSelectedElement(null);
                setSelectedRegion(null);
                setEditRequest('');
                setShowLayers(false);
            }
            const region = presentationRegionFromClientPoints(
                drag.bounds,
                drag.start,
                { x: event.clientX, y: event.clientY },
                slideWidthInches,
                slideHeightInches
            );
            drag.latestRegion = region;
            const marquee = marqueeRef.current;
            if (marquee) {
                marquee.style.left = `${(region.x / slideWidthInches) * 100}%`;
                marquee.style.top = `${(region.y / slideHeightInches) * 100}%`;
                marquee.style.width = `${(region.width / slideWidthInches) * 100}%`;
                marquee.style.height = `${(region.height / slideHeightInches) * 100}%`;
                marquee.style.opacity = '1';
            }
            event.preventDefault();
        },
        [slideHeightInches, slideWidthInches]
    );

    const finishRegionPointer = useCallback(
        (event: ReactPointerEvent<HTMLDivElement>, cancelled = false) => {
            const drag = regionDragRef.current;
            if (!drag || drag.pointerId !== event.pointerId) return;
            if (event.currentTarget.hasPointerCapture?.(event.pointerId)) event.currentTarget.releasePointerCapture?.(event.pointerId);
            regionDragRef.current = null;
            hideMarquee();
            if (!cancelled && drag.didDrag && drag.latestRegion && drag.latestRegion.width > 0.02 && drag.latestRegion.height > 0.02) {
                suppressNextClickRef.current = true;
                // Browsers normally omit `click` after a real drag. Limit the
                // suppression to this pointer sequence so the next intentional
                // element click is never swallowed.
                window.setTimeout(() => {
                    suppressNextClickRef.current = false;
                }, 0);
                setSelectedElement(null);
                setSelectedRegion(drag.latestRegion);
                setEditRequest('');
            }
        },
        [hideMarquee]
    );

    const isDark = effectiveTheme === 'dark';

    if (isLoading) {
        return (
            <div className="flex items-center justify-center h-full">
                <Loader2 className="size-8 animate-spin text-muted-foreground" />
            </div>
        );
    }

    if (error) {
        return (
            <div className="flex items-center justify-center h-full text-destructive">
                <p>Failed to load presentation: {error}</p>
            </div>
        );
    }

    const renderedSlide = renderedSlides[currentSlide];
    const slide = slides[currentSlide];
    if (!renderedSlide && !slide) return null;

    // Sort shapes: titles first, then subtitles, then body
    const sortedShapes = [...(slide?.shapes ?? [])].sort((a, b) => {
        if (a.isTitle && !b.isTitle) return -1;
        if (!a.isTitle && b.isTitle) return 1;
        if (a.isSubtitle && !b.isSubtitle) return -1;
        if (!a.isSubtitle && b.isSubtitle) return 1;
        return 0;
    });

    const scaledW = VIRTUAL_WIDTH * scale;
    const scaledH = VIRTUAL_HEIGHT * scale;

    return (
        <div className="relative flex h-full flex-col">
            {/* Slide */}
            <div ref={containerRef} className="relative flex min-h-0 flex-1 items-center justify-center overflow-hidden">
                {presentationModel && (
                    <button
                        type="button"
                        onClick={() => {
                            setIsDesignMode(value => !value);
                            setShowLayers(false);
                            setSelectedElement(null);
                            setSelectedRegion(null);
                            setEditRequest('');
                        }}
                        aria-pressed={isDesignMode}
                        title="Click an element or drag any area, then ask Alma to change it"
                        className={cn(
                            'absolute right-3 top-3 z-20 flex items-center gap-1.5 rounded-lg border px-2.5 py-1.5 text-xs font-medium shadow-sm backdrop-blur-sm transition-[color,background-color,border-color,opacity] duration-200 motion-reduce:transition-none',
                            isDesignMode
                                ? 'border-primary/50 bg-primary text-primary-foreground'
                                : 'border-border/70 bg-background/85 text-muted-foreground hover:bg-background hover:text-foreground'
                        )}
                    >
                        <MousePointer2 className="size-3.5" />
                        Design
                    </button>
                )}
                {isDesignMode && currentSlideModel && (
                    <>
                        <button
                            type="button"
                            onClick={() => setShowLayers(value => !value)}
                            aria-expanded={showLayers}
                            title="Choose any element, including layers hidden behind other elements"
                            className="absolute right-[102px] top-3 z-20 flex items-center gap-1.5 rounded-lg border border-border/70 bg-background/85 px-2.5 py-1.5 text-xs font-medium text-muted-foreground shadow-sm backdrop-blur-sm transition-colors duration-200 hover:bg-background hover:text-foreground motion-reduce:transition-none"
                        >
                            <Layers3 className="size-3.5" />
                            {currentSlideModel.elements.length}
                        </button>
                        {showLayers && (
                            <div className="absolute right-[102px] top-12 z-30 max-h-64 w-64 overflow-y-auto rounded-xl border border-border bg-background/95 p-1.5 shadow-xl backdrop-blur-md animate-in fade-in slide-in-from-top-1 duration-150 motion-reduce:animate-none">
                                <div className="px-2 py-1.5 text-[10px] font-semibold uppercase tracking-wider text-muted-foreground">
                                    Slide {currentSlide + 1} layers
                                </div>
                                {[...currentSlideModel.elements]
                                    .sort((a, b) => b.zIndex - a.zIndex)
                                    .map(element => (
                                        <button
                                            key={element.id}
                                            type="button"
                                            onClick={() => {
                                                setSelectedElement(element);
                                                setSelectedRegion(null);
                                                setEditRequest('');
                                                setShowLayers(false);
                                            }}
                                            className={cn(
                                                'flex w-full min-w-0 items-center gap-2 rounded-lg px-2 py-1.5 text-left transition-colors hover:bg-muted',
                                                selectedElement?.id === element.id && 'bg-primary/10 text-primary'
                                            )}
                                        >
                                            <span className="shrink-0 rounded bg-muted px-1.5 py-0.5 font-mono text-[10px]">{element.type}</span>
                                            <span className="min-w-0 flex-1 truncate text-xs" title={element.label}>
                                                {element.label || element.id}
                                            </span>
                                        </button>
                                    ))}
                            </div>
                        )}
                    </>
                )}
                {(isRefreshing || (isGenerating && progress)) && (
                    <div className="absolute left-3 top-3 z-20 flex items-center gap-2 rounded-full border border-border/60 bg-background/85 px-2.5 py-1 text-[11px] text-muted-foreground shadow-sm backdrop-blur-sm">
                        {isRefreshing ? (
                            <Loader2 className="size-3 animate-spin motion-reduce:animate-none" />
                        ) : (
                            <span className="size-1.5 rounded-full bg-primary motion-safe:animate-pulse" />
                        )}
                        {isRefreshing ? `Updating slide ${currentSlide + 1}` : `${progress?.slideCount ?? totalSlides} slides ready`}
                    </div>
                )}
                {/* Wrapper sized to the scaled dimensions so it participates in layout correctly */}
                <div className="flex-shrink-0" style={{ width: scaledW, height: scaledH }}>
                    <div
                        className={cn(
                            'relative overflow-hidden rounded-lg border border-border/50 shadow-lg transition-opacity duration-200 motion-reduce:transition-none',
                            isRefreshing && 'opacity-90'
                        )}
                        style={{
                            width: VIRTUAL_WIDTH,
                            height: VIRTUAL_HEIGHT,
                            transform: `scale(${scale})`,
                            transformOrigin: 'top left',
                            backgroundColor: isDark ? '#1e1e1e' : '#ffffff',
                        }}
                    >
                        {renderedSlide ? (
                            <img
                                key={renderedSlide}
                                src={renderedSlide}
                                alt={`Slide ${currentSlide + 1}`}
                                className="block size-full animate-in bg-white object-contain fade-in duration-200 motion-reduce:animate-none"
                            />
                        ) : (
                            <div className="w-full h-full p-10 flex flex-col overflow-hidden">
                                {sortedShapes.map((shape, si) => (
                                    <div key={si} className={cn('mb-3', shape.isTitle && 'mb-5')}>
                                        {shape.paragraphs.map((para, pi) => {
                                            const align = para.alignment === 'ctr' ? 'center' : para.alignment === 'r' ? 'right' : undefined;

                                            return (
                                                <div
                                                    key={pi}
                                                    className={cn(
                                                        'leading-relaxed',
                                                        shape.isTitle && 'text-3xl font-bold mb-1',
                                                        shape.isSubtitle && 'text-xl text-muted-foreground'
                                                    )}
                                                    style={{
                                                        textAlign: align,
                                                        paddingLeft: (para.level || 0) * 24,
                                                    }}
                                                >
                                                    {para.isBullet && <span className="inline-block w-5 text-center mr-1">•</span>}
                                                    {para.runs.map((run, ri) => (
                                                        <span
                                                            key={ri}
                                                            className={cn(run.bold && 'font-bold', run.italic && 'italic')}
                                                            style={{
                                                                fontSize: run.fontSize ? `${Math.min(run.fontSize, 48)}pt` : undefined,
                                                            }}
                                                        >
                                                            {run.text}
                                                        </span>
                                                    ))}
                                                </div>
                                            );
                                        })}
                                    </div>
                                ))}

                                {/* Images */}
                                {slide && slide.images.length > 0 && (
                                    <div className="flex-1 flex items-center justify-center gap-4 min-h-0 mt-2">
                                        {slide.images.map((dataUrl, i) => (
                                            <img key={i} src={dataUrl} alt="" className="max-w-full max-h-full object-contain rounded" />
                                        ))}
                                    </div>
                                )}
                            </div>
                        )}

                        {isDesignMode && currentSlideModel && (
                            <div
                                className="absolute inset-0 z-10 touch-none select-none cursor-crosshair"
                                aria-label={`Editable elements and regions on slide ${currentSlide + 1}`}
                                onPointerDownCapture={handleRegionPointerDown}
                                onPointerMove={handleRegionPointerMove}
                                onPointerUp={event => finishRegionPointer(event)}
                                onPointerCancel={event => finishRegionPointer(event, true)}
                                onClickCapture={event => {
                                    if (!suppressNextClickRef.current) return;
                                    suppressNextClickRef.current = false;
                                    event.preventDefault();
                                    event.stopPropagation();
                                }}
                            >
                                {[...currentSlideModel.elements]
                                    .sort((a, b) => a.zIndex - b.zIndex)
                                    .map(element => {
                                        const selected = selectedElement?.id === element.id;
                                        const highlighted = highlightedElementId === element.id;
                                        return (
                                            <button
                                                key={element.id}
                                                type="button"
                                                title={`${element.type}: ${element.label}`}
                                                aria-label={`Select ${element.type} ${element.label}`}
                                                onClick={event => {
                                                    event.stopPropagation();
                                                    setSelectedElement(element);
                                                    setSelectedRegion(null);
                                                    setEditRequest('');
                                                }}
                                                className={cn(
                                                    'absolute border-2 bg-primary/0 transition-[border-color,background-color,box-shadow] duration-150 motion-reduce:transition-none',
                                                    'border-transparent hover:border-primary/70 hover:bg-primary/10',
                                                    element.chartPoint && 'rounded-sm',
                                                    (selected || highlighted) && 'border-primary bg-primary/10 shadow-[0_0_0_2px_hsl(var(--background)/0.8)]'
                                                )}
                                                style={{
                                                    left: `${(element.x / slideWidthInches) * 100}%`,
                                                    top: `${(element.y / slideHeightInches) * 100}%`,
                                                    width: `${(element.w / slideWidthInches) * 100}%`,
                                                    height: `${(element.h / slideHeightInches) * 100}%`,
                                                    zIndex: element.chartPoint ? 10_000 + Math.trunc(element.zIndex) : Math.trunc(element.zIndex) + 1,
                                                }}
                                            />
                                        );
                                    })}
                                {(selectedRegion || highlightedRegion) && (
                                    <div
                                        aria-label={selectedRegion ? 'Selected slide region' : 'Highlighted slide region'}
                                        className="pointer-events-none absolute border-2 border-primary bg-primary/15 shadow-[0_0_0_2px_hsl(var(--background)/0.8)] transition-[left,top,width,height] duration-150 motion-reduce:transition-none"
                                        style={{
                                            left: `${(((selectedRegion || highlightedRegion)!.x / slideWidthInches) * 100).toFixed(4)}%`,
                                            top: `${(((selectedRegion || highlightedRegion)!.y / slideHeightInches) * 100).toFixed(4)}%`,
                                            width: `${(((selectedRegion || highlightedRegion)!.width / slideWidthInches) * 100).toFixed(4)}%`,
                                            height: `${(((selectedRegion || highlightedRegion)!.height / slideHeightInches) * 100).toFixed(4)}%`,
                                            zIndex: 10002,
                                        }}
                                    />
                                )}
                                <div
                                    ref={marqueeRef}
                                    aria-hidden="true"
                                    className="pointer-events-none absolute border-2 border-primary bg-primary/15 opacity-0 shadow-[0_0_0_1px_hsl(var(--background)/0.65)]"
                                    style={{ zIndex: 10003 }}
                                />
                            </div>
                        )}
                    </div>
                </div>

                {(selectedElement || selectedRegion) && currentSlideModel && (
                    <form
                        onSubmit={event => {
                            event.preventDefault();
                            submitDesignEdit();
                        }}
                        className="absolute bottom-3 left-1/2 z-30 w-[min(440px,calc(100%-24px))] -translate-x-1/2 rounded-xl border border-border bg-background/95 p-2.5 shadow-xl backdrop-blur-md animate-in fade-in slide-in-from-bottom-2 duration-200 motion-reduce:animate-none"
                    >
                        <div className="mb-2 flex items-center gap-2 px-0.5">
                            <span className="min-w-0 flex-1 truncate text-xs font-medium text-foreground">
                                {selectedElement
                                    ? selectedElement.chartPoint
                                        ? `Slide ${currentSlide + 1} · ${selectedElement.chartPoint.seriesName} · ${selectedElement.chartPoint.category}`
                                        : `Slide ${currentSlide + 1} · ${selectedElement.type}#${selectedElement.id}`
                                    : `Slide ${currentSlide + 1} · region ${selectedRegion!.width.toFixed(1)}×${selectedRegion!.height.toFixed(1)} in`}
                            </span>
                            <button
                                type="button"
                                onClick={() => {
                                    setSelectedElement(null);
                                    setSelectedRegion(null);
                                    setEditRequest('');
                                }}
                                aria-label="Cancel presentation edit"
                                className="rounded-md p-1 text-muted-foreground transition-colors hover:bg-muted hover:text-foreground"
                            >
                                <X className="size-3.5" />
                            </button>
                        </div>
                        <div className="flex items-end gap-2">
                            <textarea
                                autoFocus
                                rows={2}
                                value={editRequest}
                                onChange={event => setEditRequest(event.target.value)}
                                onKeyDown={event => {
                                    if ((event.metaKey || event.ctrlKey) && event.key === 'Enter') {
                                        event.preventDefault();
                                        submitDesignEdit();
                                    }
                                }}
                                placeholder={selectedRegion ? 'Describe what to change in this area…' : 'Describe what to change…'}
                                className="min-h-16 flex-1 resize-none rounded-lg border border-input bg-transparent px-2.5 py-2 text-sm outline-none transition-colors placeholder:text-muted-foreground focus:border-primary"
                            />
                            <button
                                type="submit"
                                disabled={!editRequest.trim()}
                                aria-label="Send presentation edit to Alma"
                                className="flex size-9 shrink-0 items-center justify-center rounded-lg bg-primary text-primary-foreground transition-opacity disabled:cursor-not-allowed disabled:opacity-35"
                            >
                                <Send className="size-4" />
                            </button>
                        </div>
                    </form>
                )}
            </div>

            {/* Navigation */}
            {totalSlides > 1 && (
                <div className="flex items-center justify-center gap-4 p-3 border-t border-border/50">
                    <button
                        type="button"
                        onClick={() => setCurrentSlide(prev => Math.max(0, prev - 1))}
                        disabled={currentSlide === 0}
                        className="p-1.5 rounded-md hover:bg-muted disabled:opacity-30 disabled:cursor-not-allowed transition-colors"
                    >
                        <ChevronLeft className="size-4" />
                    </button>
                    <span className="text-xs text-muted-foreground font-mono">
                        {currentSlide + 1} / {totalSlides}
                    </span>
                    <button
                        type="button"
                        onClick={() => setCurrentSlide(prev => Math.min(totalSlides - 1, prev + 1))}
                        disabled={currentSlide === totalSlides - 1}
                        className="p-1.5 rounded-md hover:bg-muted disabled:opacity-30 disabled:cursor-not-allowed transition-colors"
                    >
                        <ChevronRight className="size-4" />
                    </button>
                </div>
            )}
        </div>
    );
});
