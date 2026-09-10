import { memo, useState, useEffect, useCallback, useRef } from 'react';
import { Loader2, ChevronLeft, ChevronRight } from 'lucide-react';
import { useTheme } from '@/hooks';
import { cn } from '@/lib/utils';
import { workspaceApiClient } from '@/services/workspaceApiClient';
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

interface PptxPreviewProps {
    src: string;
    filePath: string;
    workspaceId?: string;
    isExternal: boolean;
    revision?: number;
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

export const PptxPreview = memo(function PptxPreview({ src, filePath, workspaceId, isExternal, revision }: PptxPreviewProps) {
    const [slides, setSlides] = useState<SlideData[]>([]);
    const [renderedSlides, setRenderedSlides] = useState<string[]>([]);
    const [currentSlide, setCurrentSlide] = useState(0);
    const [isLoading, setIsLoading] = useState(true);
    const [error, setError] = useState<string | null>(null);
    const { effectiveTheme } = useTheme();
    const containerRef = useRef<HTMLDivElement>(null);
    const [scale, setScale] = useState(0);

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
            try {
                setIsLoading(true);
                setError(null);
                setRenderedSlides([]);

                try {
                    const preview = await workspaceApiClient.getPresentationPreview({ workspaceId, filePath, isExternal });
                    if (mounted) {
                        setSlides([]);
                        setRenderedSlides(preview.slideUrls);
                        setCurrentSlide(0);
                        setIsLoading(false);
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
                    setSlides(parsed.slides);
                    setCurrentSlide(0);
                    setIsLoading(false);
                }
            } catch (err) {
                if (mounted) {
                    setError(err instanceof Error ? err.message : 'Failed to load presentation');
                    setIsLoading(false);
                }
            }
        };

        load();
        return () => {
            mounted = false;
            controller.abort();
            for (const objectUrl of objectUrls) URL.revokeObjectURL(objectUrl);
        };
    }, [filePath, isExternal, revision, src, workspaceId]);

    const totalSlides = renderedSlides.length || slides.length;

    // Keyboard navigation
    const handleKeyDown = useCallback(
        (e: KeyboardEvent) => {
            if (e.key === 'ArrowRight' || e.key === 'ArrowDown') {
                setCurrentSlide(prev => Math.min(totalSlides - 1, prev + 1));
            } else if (e.key === 'ArrowLeft' || e.key === 'ArrowUp') {
                setCurrentSlide(prev => Math.max(0, prev - 1));
            }
        },
        [totalSlides]
    );

    useEffect(() => {
        window.addEventListener('keydown', handleKeyDown);
        return () => window.removeEventListener('keydown', handleKeyDown);
    }, [handleKeyDown]);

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
        <div className="flex flex-col h-full">
            {/* Slide */}
            <div ref={containerRef} className="flex-1 flex items-center justify-center min-h-0 overflow-hidden">
                {/* Wrapper sized to the scaled dimensions so it participates in layout correctly */}
                <div className="flex-shrink-0" style={{ width: scaledW, height: scaledH }}>
                    <div
                        className="rounded-lg shadow-lg border border-border/50 overflow-hidden"
                        style={{
                            width: VIRTUAL_WIDTH,
                            height: VIRTUAL_HEIGHT,
                            transform: `scale(${scale})`,
                            transformOrigin: 'top left',
                            backgroundColor: isDark ? '#1e1e1e' : '#ffffff',
                        }}
                    >
                        {renderedSlide ? (
                            <img src={renderedSlide} alt={`Slide ${currentSlide + 1}`} className="block size-full bg-white object-contain" />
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
                    </div>
                </div>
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
