/** @vitest-environment jsdom */

import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

vi.mock('@/hooks', () => ({ useI18n: () => ({ t: (_key: string, fallback?: string) => fallback ?? _key }) }));
vi.mock('@/services', () => ({ personalApiClient: { decide: vi.fn() } }));

import { PersonalNoticeActions } from './PersonalNoticeActions';

const script = "Open PR: cd /tmp/alma && cat > /tmp/body.md <<'EOF'\n## 问题\n\n```\nNo Picture yet\n```\nEOF";

describe('PersonalNoticeActions', () => {
    let host: HTMLDivElement;
    let root: Root;

    beforeEach(() => {
        vi.stubGlobal('IS_REACT_ACT_ENVIRONMENT', true);
        host = document.createElement('div');
        document.body.appendChild(host);
        root = createRoot(host);
    });

    afterEach(async () => {
        await act(async () => root.unmount());
        host.remove();
        vi.unstubAllGlobals();
    });

    it('keeps the whole held call folded until Details is clicked', async () => {
        await act(async () => root.render(<PersonalNoticeActions meta={{ type: 'approval', approvalId: 'a1', status: 'pending', action: script }} />));
        expect(host.querySelector('[data-testid="personal-notice-action"]')).toBeNull();
        expect(host.textContent).not.toContain('No Picture yet');
        const toggle = [...host.querySelectorAll('button')].find(b => b.textContent === 'Details')!;
        expect(toggle.getAttribute('aria-expanded')).toBe('false');

        await act(async () => toggle.click());
        const pre = host.querySelector('[data-testid="personal-notice-action"]');
        expect(pre?.textContent).toBe(script);
        expect(toggle.getAttribute('aria-expanded')).toBe('true');
        expect(host.textContent).toContain('Approve');

        await act(async () => toggle.click());
        expect(host.querySelector('[data-testid="personal-notice-action"]')).toBeNull();
    });

    it('still opens the call once decided, and shows no Details without one', async () => {
        await act(async () => root.render(<PersonalNoticeActions meta={{ type: 'approval', approvalId: 'a1', status: 'approved', action: script }} />));
        expect(host.textContent).toContain('Approved. The run is continuing.');
        expect(host.textContent).toContain('Details');

        await act(async () => root.render(<PersonalNoticeActions meta={{ type: 'approval', approvalId: 'a1', status: 'pending' }} />));
        expect(host.textContent).not.toContain('Details');
        expect(host.textContent).toContain('Approve');
    });
});
