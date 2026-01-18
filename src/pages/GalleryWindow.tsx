import { useState, useEffect, useCallback, useRef } from 'react';
import { Masonry } from 'masonic';
import { X, ImageIcon, Loader2 } from 'lucide-react';
import { Button } from '@/components/ui/button';
import { useI18n } from '@/hooks';
import { WindowControls } from '@/components/WindowControls';
import { usePlatformContext } from '@/contexts/usePlatformContext';

interface GalleryImage {
    id: string;
    mediaType: string;
    filename?: string;
    threadId?: string;
    threadTitle?: string;
    messageId?: string;
    partIndex?: number;
    createdAt?: string;
    url?: string; // Direct URL - if provided, skip API fetch
    width?: number | null;
    height?: number | null;
    aspectRatio?: number | null;
    filePath?: string | null;
}

const PAGE_SIZE = 30;
const HEADER_HEIGHT = 73; // px - header with padding and border

// Lazy loading image component - masonic handles virtualization
const LazyImage = ({
    imageId,
    baseURL,
    initialUrl,
    alt,
    className,
}: {
    imageId: string;
    baseURL: string;
    initialUrl?: string | null;
    alt: string;
    className?: string;
}) => {
    const [hasError, setHasError] = useState(false);
    const [imageUrl, setImageUrl] = useState<string | null>(initialUrl ?? null);

    // Sync with initialUrl prop changes
    useEffect(() => {
        if (initialUrl) {
            setImageUrl(initialUrl);
            setHasError(false);
        }
    }, [initialUrl]);

    // Fetch URL if not provided
    useEffect(() => {
        if (imageUrl || initialUrl) return;

        let cancelled = false;
        const fetchUrl = async () => {
            try {
                const response = await fetch(`${baseURL}/api/gallery/images/${imageId}`);
                if (!response.ok || cancelled) return;
                const data = await response.json();
                if (!cancelled && data.url) {
                    setImageUrl(data.url);
                }
            } catch {
                // Silently fail - image will show placeholder
            }
        };
        fetchUrl();

        return () => {
            cancelled = true;
        };
    }, [baseURL, imageId, imageUrl, initialUrl]);

    // Show placeholder only when we don't have a URL yet, or there's an error
    const showPlaceholder = !imageUrl || hasError;

    return (
        <div className="relative">
            {showPlaceholder && <div className="w-full aspect-square bg-muted/50 animate-pulse rounded-lg" />}
            {imageUrl && !hasError && <img src={imageUrl} alt={alt} loading="lazy" className={className} onError={() => setHasError(true)} />}
        </div>
    );
};

// Calculate aspect ratio with fallback to 1 (square) for invalid values
function getAspectRatio(data: GalleryImage): string {
    if (data.width && data.height && data.width > 0 && data.height > 0) {
        return `${data.width} / ${data.height}`;
    }
    if (data.aspectRatio && data.aspectRatio > 0 && Number.isFinite(data.aspectRatio)) {
        return String(data.aspectRatio);
    }
    return '1'; // Default to square
}

// Masonry layout using masonic (virtualized, responsive)
function MasonryGrid({ images, baseURL, onImageClick }: { images: GalleryImage[]; baseURL: string; onImageClick: (index: number) => void }) {
    const renderCard = useCallback(
        ({ data, index }: { data: GalleryImage; index: number }) => {
            return (
                <div
                    className="relative group cursor-pointer rounded-lg overflow-hidden bg-muted/30 hover:ring-2 hover:ring-primary/50 transition-all duration-200"
                    style={{ aspectRatio: getAspectRatio(data) }}
                    onClick={() => onImageClick(index)}
                >
                    <LazyImage
                        imageId={data.id}
                        baseURL={baseURL}
                        initialUrl={data.url}
                        alt={data.filename || 'Gallery image'}
                        className="w-full h-full object-cover block"
                    />
                    <div className="absolute inset-0 bg-gradient-to-t from-black/60 via-transparent to-transparent opacity-0 group-hover:opacity-100 transition-opacity duration-200 pointer-events-none" />
                    <div className="absolute bottom-0 left-0 right-0 p-2 text-white text-xs opacity-0 group-hover:opacity-100 transition-opacity duration-200 truncate pointer-events-none">
                        {data.threadTitle}
                    </div>
                </div>
            );
        },
        [baseURL, onImageClick]
    );

    return (
        <div className="p-4">
            <Masonry items={images} itemKey={item => item.id} columnGutter={12} overscanBy={5} render={renderCard} columnWidth={220} />
        </div>
    );
}

export function GalleryWindow() {
    const { t } = useI18n();
    const [images, setImages] = useState<GalleryImage[]>([]);
    const [totalCount, setTotalCount] = useState<number>(0);
    const [isLoading, setIsLoading] = useState(true);
    const [isLoadingMore, setIsLoadingMore] = useState(false);
    const [error, setError] = useState<string | null>(null);
    const [baseURL, setBaseURL] = useState<string>('');
    const [hasMore, setHasMore] = useState(true);
    const isLoadingRef = useRef(false);
    const contentRef = useRef<HTMLDivElement>(null);
    const { isMac } = usePlatformContext();

    // Fetch images with pagination
    const fetchImages = useCallback(async (url: string, offset: number, append: boolean) => {
        if (isLoadingRef.current) return;
        isLoadingRef.current = true;

        try {
            if (append) {
                setIsLoadingMore(true);
            } else {
                setIsLoading(true);
            }
            setError(null);

            const response = await fetch(`${url}/api/gallery/images?limit=${PAGE_SIZE}&offset=${offset}`);
            if (!response.ok) {
                throw new Error('Failed to fetch gallery images');
            }

            const data = await response.json();

            if (data.images) {
                // New paginated response format
                if (append) {
                    setImages(prev => [...prev, ...data.images]);
                } else {
                    setImages(data.images);
                }
                setHasMore(data.hasMore);
                if (typeof data.total === 'number') {
                    setTotalCount(data.total);
                }
            } else if (Array.isArray(data)) {
                // Legacy response format (all images at once)
                setImages(data);
                setHasMore(false);
                setTotalCount(data.length);
            }
        } catch (err) {
            console.error('Error fetching gallery images:', err);
            setError(err instanceof Error ? err.message : 'Unknown error');
        } finally {
            setIsLoading(false);
            setIsLoadingMore(false);
            isLoadingRef.current = false;
        }
    }, []);

    // Initial fetch
    useEffect(() => {
        const init = async () => {
            try {
                const info = await window.apiServer.getInfo();
                if (!info.baseURL) {
                    throw new Error('API server not available');
                }
                setBaseURL(info.baseURL);
                fetchImages(info.baseURL, 0, false);
            } catch (err) {
                console.error('Error initializing gallery:', err);
                setError(err instanceof Error ? err.message : 'Unknown error');
                setIsLoading(false);
            }
        };
        init();
    }, [fetchImages]);

    // Load more when scrolling to bottom
    const loadMore = useCallback(() => {
        if (baseURL && hasMore && !isLoadingRef.current) {
            fetchImages(baseURL, images.length, true);
        }
    }, [baseURL, hasMore, images.length, fetchImages]);

    // Window scroll listener for infinite loading
    // NOTE: masonic requires window scroll for virtualization to work properly.
    // Using a custom scroll container breaks masonic's ability to detect scroll position.
    // See postmortem/020-gallery-masonry-layout.md for details.
    useEffect(() => {
        if (isLoading || !hasMore) return;

        const handleScroll = () => {
            const scrollTop = window.scrollY;
            const windowHeight = window.innerHeight;
            const documentHeight = document.documentElement.scrollHeight;

            if (documentHeight - scrollTop - windowHeight < 300) {
                loadMore();
            }
        };

        window.addEventListener('scroll', handleScroll, { passive: true });
        return () => window.removeEventListener('scroll', handleScroll);
    }, [isLoading, hasMore, loadMore]);

    // Handle image click - open lightbox in new window
    const handleImageClick = useCallback(
        (index: number) => {
            if (window.lightboxWindow) {
                window.lightboxWindow.open({ images, currentIndex: index, totalCount, hasMore }).catch(console.error);
            }
        },
        [images, totalCount, hasMore]
    );

    const handleCloseWindow = useCallback(() => {
        if (window.galleryWindow?.close) {
            window.galleryWindow.close();
        } else {
            window.close();
        }
    }, []);

    return (
        <div className={`gallery-shell min-h-screen bg-transparent relative ${isMac ? 'rounded-[26px] overflow-hidden' : ''}`}>
            {/* Background layer for transparent windows */}
            <div className={`absolute inset-0 bg-slate-100 dark:bg-background ${isMac ? 'rounded-[26px]' : ''}`} />

            {/* Header - fixed at top for window scroll */}
            <div
                className="fixed top-0 left-0 right-0 z-20 flex items-center justify-between px-6 py-4 border-b border-border bg-slate-100 dark:bg-background"
                style={{ WebkitAppRegion: 'drag' } as React.CSSProperties}
            >
                <div className="flex items-center gap-3">
                    <ImageIcon className="w-5 h-5 text-muted-foreground" />
                    <h1 className="text-lg font-semibold">{t('gallery.title')}</h1>
                    {!isLoading && totalCount > 0 && <span className="text-sm text-muted-foreground">({totalCount})</span>}
                </div>
                <div style={{ WebkitAppRegion: 'no-drag' } as React.CSSProperties}>
                    {isMac ? (
                        <Button variant="ghost" size="icon" onClick={handleCloseWindow} className="text-muted-foreground hover:text-foreground">
                            <X className="w-4 h-4" />
                        </Button>
                    ) : (
                        <WindowControls />
                    )}
                </div>
            </div>

            {/* Content - natural flow, relies on window scroll for masonic virtualization */}
            <div ref={contentRef} className="relative z-10" style={{ paddingTop: HEADER_HEIGHT }}>
                {isLoading ? (
                    <div className="flex items-center justify-center" style={{ height: `calc(100vh - ${HEADER_HEIGHT}px)` }}>
                        <div className="text-center">
                            <div className="animate-spin rounded-full h-8 w-8 border-b-2 border-primary mx-auto mb-4"></div>
                            <p className="text-muted-foreground">{t('common.loading')}</p>
                        </div>
                    </div>
                ) : error ? (
                    <div className="flex items-center justify-center" style={{ height: `calc(100vh - ${HEADER_HEIGHT}px)` }}>
                        <div className="text-center text-destructive">
                            <p>{error}</p>
                        </div>
                    </div>
                ) : images.length === 0 ? (
                    <div className="flex items-center justify-center" style={{ height: `calc(100vh - ${HEADER_HEIGHT}px)` }}>
                        <div className="text-center text-muted-foreground">
                            <ImageIcon className="w-12 h-12 mx-auto mb-4 opacity-50" />
                            <p>{t('gallery.empty')}</p>
                        </div>
                    </div>
                ) : (
                    <>
                        <MasonryGrid images={images} baseURL={baseURL} onImageClick={handleImageClick} />
                        {/* Loading indicator */}
                        {isLoadingMore && (
                            <div className="flex items-center justify-center py-6">
                                <div className="flex items-center gap-2 text-muted-foreground">
                                    <Loader2 className="w-5 h-5 animate-spin" />
                                    <span className="text-sm">{t('common.loading')}</span>
                                </div>
                            </div>
                        )}
                    </>
                )}
            </div>
        </div>
    );
}
