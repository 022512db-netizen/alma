import { describe, expect, it } from 'vitest';
import { COLLAPSED_CHROME_LEFT_RESERVE_PX, resolveChromeActionsLeft } from './layoutChromeGeometry';

describe('resolveChromeActionsLeft', () => {
    it('reserves the pinned app title when a retro Windows sidebar is collapsed', () => {
        expect(
            resolveChromeActionsLeft({
                isIOS: false,
                isMac: false,
                isRetroTheme: true,
                sidebarCollapsed: true,
                sidebarWidth: 260,
            })
        ).toBe(`${COLLAPSED_CHROME_LEFT_RESERVE_PX}px`);
    });

    it('keeps plain Windows collapsed actions against the window edge', () => {
        expect(
            resolveChromeActionsLeft({
                isIOS: false,
                isMac: false,
                isRetroTheme: false,
                sidebarCollapsed: true,
                sidebarWidth: 260,
            })
        ).toBe('0px');
    });

    it('preserves the macOS title-bar reserve', () => {
        expect(
            resolveChromeActionsLeft({
                isIOS: false,
                isMac: true,
                isRetroTheme: false,
                sidebarCollapsed: true,
                sidebarWidth: 260,
            })
        ).toBe(`${COLLAPSED_CHROME_LEFT_RESERVE_PX}px`);
    });

    it('aligns expanded actions to the sidebar cards on every desktop theme', () => {
        expect(
            resolveChromeActionsLeft({
                isIOS: false,
                isMac: false,
                isRetroTheme: true,
                sidebarCollapsed: false,
                sidebarWidth: 260,
            })
        ).toBe('max(74px, calc(248.75px - 5.75rem))');
    });

    it('keeps the phone action row anchored to both viewport edges', () => {
        expect(
            resolveChromeActionsLeft({
                isIOS: true,
                isMac: false,
                isRetroTheme: true,
                sidebarCollapsed: true,
                sidebarWidth: 260,
            })
        ).toBe('0px');
    });
});
