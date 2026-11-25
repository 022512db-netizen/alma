// @vitest-environment jsdom
import { afterEach, describe, expect, it, vi } from 'vitest';
import type { PhoneConnectionState } from '@/lib/phoneConnection';
import { installConnectionNotice } from './connectionNotice';

function store(initial: PhoneConnectionState) {
    let state = initial;
    const listeners = new Set<() => void>();
    return {
        getState: () => state,
        subscribe: (l: () => void) => {
            listeners.add(l);
            return () => listeners.delete(l);
        },
        set(next: Partial<PhoneConnectionState>) {
            state = { ...state, ...next };
            for (const l of listeners) l();
        },
        listeners,
    };
}

const notice = () => document.querySelector('[data-connection-notice]') as HTMLElement | null;

afterEach(() => {
    vi.useRealTimers();
    document.body.innerHTML = '';
});

describe('connected window connection notice', () => {
    // jym (Discord): the other computer's window stayed blank white when the
    // tunnel never came up — the app had no settings or theme to draw.
    it('shows the error and a retry when the tunnel fails before it was ever online', () => {
        const s = store({ kind: 'relay', status: 'connecting', peer: 'relay.alma.now' });
        const reload = vi.fn();
        installConnectionNotice({ ...s, reload, languages: ['zh-CN'] });
        s.set({ status: 'error', error: 'Failed to open relay tunnel' });
        const el = notice();
        expect(el).not.toBeNull();
        expect(el!.textContent).toContain('连不上另一台电脑');
        expect(el!.textContent).toContain('relay.alma.now — Failed to open relay tunnel');
        el!.querySelector('button')!.click();
        expect(reload).toHaveBeenCalledOnce();
        // The app redials; the failure stays on screen, with its retry.
        s.set({ status: 'connecting', error: undefined });
        expect(notice()!.textContent).toContain('连不上另一台电脑');
        expect(notice()!.querySelector('button')!.hidden).toBe(false);
        s.set({ status: 'online' });
        expect(notice()).toBeNull();
    });

    it('waits through the store default (local, online) until the bridge dials', () => {
        const s = store({ kind: 'local', status: 'online', peer: '' });
        installConnectionNotice({ ...s, languages: ['en'] });
        expect(s.listeners.size).toBe(1);
        s.set({ kind: 'relay', status: 'connecting', peer: 'relay.alma.now' });
        s.set({ status: 'error', error: 'Failed to open relay tunnel' });
        expect(notice()!.textContent).toContain('Can’t reach the other computer');
    });

    it('says it is connecting when the tunnel is slow, and leaves once online', () => {
        vi.useFakeTimers();
        const s = store({ kind: 'relay', status: 'connecting', peer: '192.168.1.9:23001' });
        installConnectionNotice({ ...s, languages: ['en-US'] });
        expect(notice()).toBeNull();
        vi.advanceTimersByTime(1000);
        expect(notice()!.textContent).toContain('Connecting to 192.168.1.9:23001');
        expect(notice()!.querySelector('button')!.hidden).toBe(true);
        // A road that neither opens nor fails: the retry shows up anyway.
        vi.advanceTimersByTime(15_000);
        expect(notice()!.querySelector('button')!.hidden).toBe(false);
        s.set({ status: 'online' });
        expect(notice()).toBeNull();
        expect(s.listeners.size).toBe(0);
    });

    it('never shows when the tunnel comes up quickly, and ignores later drops', () => {
        vi.useFakeTimers();
        const s = store({ kind: 'relay', status: 'connecting', peer: 'relay.alma.now' });
        installConnectionNotice({ ...s, languages: ['en'] });
        s.set({ status: 'online' });
        vi.advanceTimersByTime(5000);
        s.set({ status: 'error', error: 'lost' });
        expect(notice()).toBeNull();
    });
});
