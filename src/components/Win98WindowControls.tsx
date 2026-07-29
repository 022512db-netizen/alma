import React, { useEffect } from 'react';
import { useI18n } from '@/hooks';
import { useIsWin98Theme } from '@/hooks/useIsWin98Theme';

/**
 * Windows 98 window controls: minimize / maximize / close as beveled silver
 * buttons (visuals in win98.css). Renders nothing unless the win98 theme is
 * active — hosts mount it unconditionally in the title bar's right corner.
 */
export function Win98WindowControls() {
    const { t } = useI18n();
    const active = useIsWin98Theme();

    // Classic inactive title bar: while the theme is active, mirror the
    // window's focus onto the root so win98.css can swap the navy gradient
    // for the gray one (98.css .title-bar.inactive).
    //
    // This must track the WINDOW's focus (BrowserWindow focus/blur from the
    // main process), NOT the host document's: clicking into the preview
    // <webview> moves DOM focus into the guest webContents, blurring the
    // host document while the OS window stays perfectly focused — DOM
    // blur/hasFocus() painted the title bar gray on every preview click.
    useEffect(() => {
        const root = document.documentElement;
        if (!active) {
            root.removeAttribute('data-win98-blurred');
            return;
        }
        const apply = (focused: boolean) => {
            if (focused) root.removeAttribute('data-win98-blurred');
            else root.setAttribute('data-win98-blurred', '');
        };
        let cleanup: (() => void) | undefined;
        if (window.windowControls?.onFocusChange) {
            cleanup = window.windowControls.onFocusChange(apply);
            // Initial state: the window-level event only fires on change, so
            // seed from document focus — inaccurate only in the narrow "boot
            // while a webview holds focus" case, corrected by the next event.
            apply(document.hasFocus());
        } else {
            // No IPC bridge (tests / exotic hosts): fall back to DOM focus.
            const sync = () => apply(document.hasFocus());
            sync();
            window.addEventListener('focus', sync);
            window.addEventListener('blur', sync);
            cleanup = () => {
                window.removeEventListener('focus', sync);
                window.removeEventListener('blur', sync);
            };
        }
        return () => {
            cleanup?.();
            root.removeAttribute('data-win98-blurred');
        };
    }, [active]);

    if (!active) return null;

    return (
        <div className="win98-window-controls" style={{ WebkitAppRegion: 'no-drag' } as React.CSSProperties}>
            <button
                type="button"
                style={{ WebkitAppRegion: 'no-drag' } as React.CSSProperties}
                title={t('windowControls.minimize')}
                onClick={() => void window.windowControls?.minimize()}
            >
                <svg width="8" height="7" viewBox="0 0 8 7" aria-hidden shapeRendering="crispEdges">
                    <rect x="0" y="5" width="6" height="2" fill="currentColor" />
                </svg>
            </button>
            <button
                type="button"
                style={{ WebkitAppRegion: 'no-drag' } as React.CSSProperties}
                title={t('windowControls.maximize')}
                onClick={() => void window.windowControls?.maximize()}
            >
                <svg width="9" height="8" viewBox="0 0 9 8" aria-hidden shapeRendering="crispEdges">
                    <path d="M0 0h9v8H0V0zm1 3v4h7V3H1z" fill="currentColor" />
                </svg>
            </button>
            <button
                type="button"
                className="win98-close"
                style={{ WebkitAppRegion: 'no-drag' } as React.CSSProperties}
                title={t('windowControls.close')}
                onClick={() => void window.windowControls?.close()}
            >
                <svg width="8" height="7" viewBox="0 0 8 7" aria-hidden>
                    <path d="M0.5 0.5l7 6M7.5 0.5l-7 6" stroke="currentColor" strokeWidth="1.6" fill="none" />
                </svg>
            </button>
        </div>
    );
}
