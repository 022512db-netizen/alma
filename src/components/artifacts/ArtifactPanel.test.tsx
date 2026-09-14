/** @vitest-environment jsdom */
import { act, type ReactNode } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

Object.assign(globalThis, { IS_REACT_ACT_ENVIRONMENT: true });

const state = vi.hoisted(() => ({
    platform: 'win32',
    retro: false,
    close: vi.fn(),
    mode: vi.fn(),
    resize: vi.fn(),
    width: vi.fn(),
    select: vi.fn(),
    remove: vi.fn(),
    copy: vi.fn(),
}));
vi.mock('@/hooks', () => ({ useI18n: () => ({ t: (key: string) => key }) }));
vi.mock('@/hooks/useIsWin98Theme', () => ({ useIsWin98Theme: () => state.retro }));
vi.mock('@/contexts/usePlatformContext', () => ({
    usePlatformContext: () => ({ platform: state.platform, isMac: state.platform === 'darwin', isIOS: state.platform === 'ios' }),
}));
vi.mock('@/contexts/useSidebarContext', () => ({ useSidebarContext: () => ({ collapsed: true, width: 260 }) }));
vi.mock('@/contexts/useArtifactPanelContext', () => ({
    useArtifactPanelContext: () => ({
        isOpen: true,
        setIsOpen: state.close,
        width: 380,
        setWidth: state.width,
        isResizing: false,
        setIsResizing: state.resize,
        activeArtifactId: 'preview',
        setActiveArtifactId: state.select,
        viewMode: 'preview',
        setViewMode: state.mode,
        artifacts: [{ id: 'preview', title: '超长标题'.repeat(50), type: 'html', content: '<p>Preview</p>' }],
        removeArtifact: state.remove,
    }),
}));
vi.mock('@/lib/clipboard', () => ({ writeTextToClipboard: state.copy }));
vi.mock('./ArtifactContent', () => ({ ArtifactContent: () => <div>Preview content</div> }));
vi.mock('@/components/WindowControls', () => ({ WindowControls: () => <div data-test-window-controls /> }));
vi.mock('@/components/ui/tooltip', () => ({
    Tooltip: ({ children }: { children: ReactNode }) => <>{children}</>,
    TooltipTrigger: ({ children }: { children: ReactNode }) => <>{children}</>,
    TooltipContent: () => null,
}));

import { ArtifactPanel } from './ArtifactPanel';

let host: HTMLDivElement;
let root: Root;
beforeEach(() => {
    vi.clearAllMocks();
    state.platform = 'win32';
    state.retro = false;
    host = document.createElement('div');
    document.body.appendChild(host);
    root = createRoot(host);
});
afterEach(async () => {
    await act(async () => root.unmount());
    host.remove();
});

async function render() {
    await act(async () => root.render(<ArtifactPanel />));
}
async function click(label: string) {
    const button = document.querySelector<HTMLButtonElement>(`button[aria-label="${label}"]`);
    expect(button).not.toBeNull();
    await act(async () => button!.click());
}

describe('legacy artifact toolbar', () => {
    it.each(['win32', 'linux', 'darwin', 'ios', 'connected'])('reserves only actual overlay controls on %s', async platform => {
        state.platform = platform;
        await render();
        const header = host.querySelector<HTMLElement>('[data-artifact-panel-header]')!;
        expect(header.style.paddingRight).toBe(['win32', 'linux'].includes(platform) ? '6.5rem' : '');
        expect(header.classList.contains('flex-wrap')).toBe(true);
        expect(header.textContent).toContain('超长标题');
        expect(host.querySelectorAll('button[aria-label]')).toHaveLength(6);
        expect(Array.from(host.querySelectorAll('button[aria-label]')).every(button => button.getAttribute('data-button-size') === 'icon-xs')).toBe(true);
    });
    it('keeps preview/code, copy and close actions functional', async () => {
        await render();
        await click('artifact.viewMode.code');
        expect(state.mode).toHaveBeenCalledWith('code');
        await click('artifact.viewMode.preview');
        expect(state.mode).toHaveBeenCalledWith('preview');
        await click('artifact.actions.copy');
        expect(state.copy).toHaveBeenCalledWith('<p>Preview</p>');
        await click('common.close');
        expect(state.close).toHaveBeenCalledWith(false);
    });
    it('hosts real window controls in fullscreen instead of covering them', async () => {
        await render();
        await click('artifact.actions.fullscreen');
        expect(document.querySelector('[data-test-window-controls]')).not.toBeNull();
        expect(document.querySelector<HTMLElement>('[data-artifact-panel-header]')!.style.paddingRight).toBe('');
        await click('artifact.actions.exitFullscreen');
        expect(document.querySelector('[data-test-window-controls]')).toBeNull();
    });
    it('does not reserve standard controls in the retro theme', async () => {
        state.retro = true;
        await render();
        expect(host.querySelector<HTMLElement>('[data-artifact-panel-header]')!.style.paddingRight).toBe('');
    });
});
