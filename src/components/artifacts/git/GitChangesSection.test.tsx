// @vitest-environment jsdom
import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
const stage = vi.hoisted(() => ({
    stageFiles: vi.fn(async () => {}),
    stageAllFiles: vi.fn(async () => {}),
    unstageFiles: vi.fn(async () => {}),
    unstageAllFiles: vi.fn(async () => {}),
}));
vi.mock('@/lib/i18n', () => ({ default: { t: (key: string) => key } }));
vi.mock('@/services/workspaceApiClient', () => ({ workspaceApiClient: stage }));
import { GitChangesSection } from './GitChangesSection';
describe('commit change selection', () => {
    let root: Root;
    let container: HTMLDivElement;
    beforeEach(() => {
        Object.assign(globalThis, { IS_REACT_ACT_ENVIRONMENT: true });
        container = document.createElement('div');
        document.body.append(container);
        root = createRoot(container);
        vi.clearAllMocks();
    });
    afterEach(async () => {
        await act(() => root.unmount());
        container.remove();
    });
    const render = () =>
        act(() =>
            root.render(
                <GitChangesSection
                    workspaceId="ws"
                    staged={[]}
                    conflicted={[]}
                    unstaged={[{ path: 'a.ts', status: 'modified', staged: false }]}
                    onRefresh={() => {}}
                />
            )
        );
    it('keeps a visible master checkbox after collapsing without blank leading columns', async () => {
        await render();
        expect(container.querySelectorAll('[role="checkbox"]')).toHaveLength(2);
        const header = container.querySelector('button[aria-expanded]') as HTMLButtonElement;
        expect(header.parentElement?.className).not.toContain('pl-3');
        await act(() => header.click());
        expect(header.getAttribute('aria-expanded')).toBe('false');
        expect(container.querySelectorAll('[role="checkbox"]')).toHaveLength(1);
        expect(container.querySelector('[role="checkbox"]')?.className).toContain('border-foreground/50');
    });
    it('master selection stages all files without toggling the section', async () => {
        await render();
        const master = container.querySelector('[role="checkbox"]') as HTMLButtonElement;
        await act(async () => master.click());
        expect(stage.stageAllFiles).toHaveBeenCalledWith('ws');
        expect(stage.stageFiles).not.toHaveBeenCalled();
        expect(container.querySelector('button[aria-expanded]')?.getAttribute('aria-expanded')).toBe('true');
    });
});
