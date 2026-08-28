'use client';

import { useState, useCallback, useEffect, useRef, createContext, useContext, type ReactNode, useMemo } from 'react';
import { createPortal } from 'react-dom';
import { useTranslation } from 'react-i18next';
import { Copy, ExternalLink, Save } from 'lucide-react';
import { copyImageFromUrlToClipboard } from '@/lib/clipboard';

type MenuDirection = 'up' | 'down';

type ImageContextMenuState = {
    top: number;
    left: number;
    direction: MenuDirection;
    url: string;
    filename?: string;
};

interface ImageContextMenuContextValue {
    handleImageContextMenu: (event: React.MouseEvent<HTMLImageElement>, url: string, filename?: string) => void;
}

const ImageContextMenuContext = createContext<ImageContextMenuContextValue | null>(null);

// eslint-disable-next-line react-refresh/only-export-components
export function useImageContextMenuHandler(): ImageContextMenuContextValue | null {
    return useContext(ImageContextMenuContext);
}

interface ImageContextMenuProviderProps {
    children: ReactNode;
}

export function ImageContextMenuProvider({ children }: ImageContextMenuProviderProps) {
    const { t } = useTranslation();
    const [imageMenuState, setImageMenuState] = useState<ImageContextMenuState | null>(null);
    const imageMenuRef = useRef<HTMLDivElement | null>(null);

    const hideImageMenu = useCallback(() => {
        setImageMenuState(null);
    }, []);

    const getSafeMenuPosition = useCallback((clientX: number, clientY: number): { left: number; top: number; direction: MenuDirection } => {
        if (typeof window === 'undefined') {
            return { left: clientX, top: clientY, direction: 'down' };
        }

        const MENU_WIDTH = 220;
        const MENU_HEIGHT = 120;
        const PADDING = 12;
        const POINTER_OFFSET = 8;

        let left = clientX;
        if (left + MENU_WIDTH + PADDING > window.innerWidth) {
            left = Math.max(PADDING, window.innerWidth - MENU_WIDTH - PADDING);
        }

        const needsToOpenUp = clientY + MENU_HEIGHT + POINTER_OFFSET + PADDING > window.innerHeight;
        const direction: MenuDirection = needsToOpenUp ? 'up' : 'down';
        const rawTop = needsToOpenUp ? clientY - MENU_HEIGHT - POINTER_OFFSET : clientY + POINTER_OFFSET;
        const minTop = PADDING;
        const maxTop = Math.max(PADDING, window.innerHeight - MENU_HEIGHT - PADDING);
        const top = Math.min(Math.max(rawTop, minTop), maxTop);

        return { left, top, direction };
    }, []);

    const handleImageContextMenu = useCallback(
        (event: React.MouseEvent<HTMLImageElement>, url: string, filename?: string) => {
            event.preventDefault();
            event.stopPropagation();

            const { clientX, clientY } = event;
            const { left, top, direction } = getSafeMenuPosition(clientX, clientY);

            setImageMenuState({
                url,
                filename,
                left,
                top,
                direction,
            });
        },
        [getSafeMenuPosition]
    );

    const openImageInLightbox = useCallback(async (url: string, filename?: string) => {
        if (typeof window === 'undefined' || !window.lightboxWindow?.open) return;
        try {
            await window.lightboxWindow.open({
                images: [
                    {
                        id: url,
                        mediaType: 'image/png',
                        filename,
                        url,
                    },
                ],
                currentIndex: 0,
            });
        } catch (error) {
            console.error('Failed to open image in lightbox:', error);
        }
    }, []);

    const fetchImageBlob = useCallback(async (url: string) => {
        const response = await fetch(url);
        if (!response.ok) {
            throw new Error('Failed to fetch image data');
        }
        return response.blob();
    }, []);

    const copyImageToClipboard = useCallback(async (url: string) => {
        const success = await copyImageFromUrlToClipboard(url);
        if (!success) {
            throw new Error('Failed to copy image to clipboard');
        }
    }, []);

    const getDownloadFileName = useCallback((filename?: string, blob?: Blob) => {
        if (filename && filename.includes('.')) return filename;
        if (filename && !filename.includes('.') && blob?.type) {
            const extension = blob.type.split('/')[1]?.split('+')[0];
            return extension ? `${filename}.${extension}` : filename;
        }
        if (blob?.type) {
            const extension = blob.type.split('/')[1]?.split('+')[0] || 'png';
            return `image-${Date.now()}.${extension}`;
        }
        return `image-${Date.now()}.png`;
    }, []);

    const saveImageToDisk = useCallback(
        async (url: string, filename?: string) => {
            if (typeof document === 'undefined') return;
            const blob = await fetchImageBlob(url);
            const objectUrl = URL.createObjectURL(blob);
            const downloadName = getDownloadFileName(filename, blob);

            const link = document.createElement('a');
            link.href = objectUrl;
            link.download = downloadName;
            document.body.appendChild(link);
            link.click();
            document.body.removeChild(link);
            URL.revokeObjectURL(objectUrl);
        },
        [fetchImageBlob, getDownloadFileName]
    );

    const handleImageMenuAction = useCallback(
        async (action: 'copy' | 'open' | 'save') => {
            if (!imageMenuState) return;
            const { url, filename } = imageMenuState;
            try {
                if (action === 'copy') {
                    await copyImageToClipboard(url);
                } else if (action === 'open') {
                    await openImageInLightbox(url, filename);
                } else if (action === 'save') {
                    await saveImageToDisk(url, filename);
                }
            } catch (error) {
                console.error('Image action failed:', error);
            } finally {
                hideImageMenu();
            }
        },
        [imageMenuState, copyImageToClipboard, openImageInLightbox, saveImageToDisk, hideImageMenu]
    );

    // Event listeners for closing the menu
    useEffect(() => {
        if (!imageMenuState) return;
        if (typeof window === 'undefined' || typeof document === 'undefined') return;

        const handleMouseDown = (event: MouseEvent) => {
            if (imageMenuRef.current && !imageMenuRef.current.contains(event.target as Node)) {
                hideImageMenu();
            }
        };

        const handleKeyDown = (event: KeyboardEvent) => {
            if (event.key === 'Escape') {
                hideImageMenu();
            }
        };

        const handleScroll = () => hideImageMenu();

        document.addEventListener('mousedown', handleMouseDown);
        window.addEventListener('scroll', handleScroll, true);
        window.addEventListener('resize', hideImageMenu);
        window.addEventListener('keydown', handleKeyDown);

        return () => {
            document.removeEventListener('mousedown', handleMouseDown);
            window.removeEventListener('scroll', handleScroll, true);
            window.removeEventListener('resize', hideImageMenu);
            window.removeEventListener('keydown', handleKeyDown);
        };
    }, [imageMenuState, hideImageMenu]);

    // Memoized: this provider lives inside <Response>, which re-renders on every
    // typewriter commit while a message streams. A fresh value object per render
    // made React walk the entire markdown fiber subtree (thousands of fibers) on
    // each commit looking for consumers (propagateContextChange in profiles).
    const contextValue = useMemo<ImageContextMenuContextValue>(() => ({ handleImageContextMenu }), [handleImageContextMenu]);

    const imageMenuPortal =
        imageMenuState && typeof document !== 'undefined'
            ? createPortal(
                  <div
                      ref={imageMenuRef}
                      role="menu"
                      style={{ top: imageMenuState.top, left: imageMenuState.left }}
                      data-direction={imageMenuState.direction}
                      className="message-menu fixed z-[2050] min-w-[200px] overflow-hidden select-none rounded-xl border bg-popover/95 p-1 supports-[backdrop-filter]:backdrop-blur-xl shadow-md text-ui-sm text-popover-foreground [&>button]:rounded-md [&>button]:mb-0.5 [&>button:last-child]:mb-0"
                      onClick={event => event.stopPropagation()}
                      onContextMenu={event => event.preventDefault()}
                  >
                      <button
                          className="w-full text-left px-3 h-9 leading-9 hover:bg-muted/50 transition-all duration-200 flex items-center gap-2"
                          onClick={() => handleImageMenuAction('copy')}
                      >
                          <Copy className="w-3.5 h-3.5 flex-shrink-0" />
                          {t('chat.imageMenu.copyImage')}
                      </button>
                      <button
                          className="w-full text-left px-3 h-9 leading-9 hover:bg-muted/50 transition-all duration-200 flex items-center gap-2"
                          onClick={() => handleImageMenuAction('open')}
                      >
                          <ExternalLink className="w-3.5 h-3.5 flex-shrink-0" />
                          {t('chat.imageMenu.openImage')}
                      </button>
                      <button
                          className="w-full text-left px-3 h-9 leading-9 hover:bg-muted/50 transition-all duration-200 flex items-center gap-2"
                          onClick={() => handleImageMenuAction('save')}
                      >
                          <Save className="w-3.5 h-3.5 flex-shrink-0" />
                          {t('chat.imageMenu.saveImage')}
                      </button>
                  </div>,
                  document.body
              )
            : null;

    return (
        <ImageContextMenuContext.Provider value={contextValue}>
            {children}
            {imageMenuPortal}
        </ImageContextMenuContext.Provider>
    );
}
