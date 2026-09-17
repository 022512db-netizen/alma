import { describe, expect, it } from 'vitest';
import { resolveSettingsWindowControlMode, resolveThreadTitleBarPresentation, windowChromeRightPadding } from './windowChrome';

describe('standard window chrome reservation in every dock', () => {
    it.each(['win32', 'linux'] as const)('reserves density-scaled chrome on %s', platform => {
        expect(windowChromeRightPadding(platform, false)).toBe('6.5rem');
        expect(windowChromeRightPadding(platform, true)).toBeUndefined();
    });
    it.each(['darwin', 'ios', 'connected'] as const)('does not leave phantom space on %s', platform => {
        expect(windowChromeRightPadding(platform, false)).toBeUndefined();
    });
});

describe('window chrome', () => {
    it('uses the actual native frame in temporary handoff windows, in all themes', () => {
        expect(resolveSettingsWindowControlMode('connected', false)).toBe('native');
        expect(resolveSettingsWindowControlMode('connected', true)).toBe('native');
    });
    it('draws DOM controls on Windows — a hidden title bar there has no caption buttons', () => {
        expect(resolveSettingsWindowControlMode('win32', false)).toBe('standard-dom');
        expect(resolveSettingsWindowControlMode('win32', true)).toBe('retro-dom');
    });

    it('keeps DOM controls where the platform window does not provide them', () => {
        expect(resolveSettingsWindowControlMode('darwin', false)).toBe('standard-dom');
        expect(resolveSettingsWindowControlMode('darwin', true)).toBe('retro-dom');
        expect(resolveSettingsWindowControlMode('linux', false)).toBe('standard-dom');
    });

    it('reduces every retro title bar to one centered metadata line', () => {
        expect(resolveThreadTitleBarPresentation('win32', true)).toEqual({
            metaAlign: 'center',
            portalMeta: true,
            showCollapsedThreadTitle: false,
        });
    });

    it('preserves the regular platform title layout outside retro themes', () => {
        expect(resolveThreadTitleBarPresentation('win32', false)).toEqual({
            metaAlign: 'left',
            portalMeta: false,
            showCollapsedThreadTitle: true,
        });
        expect(resolveThreadTitleBarPresentation('darwin', false).metaAlign).toBe('center');
    });
});
