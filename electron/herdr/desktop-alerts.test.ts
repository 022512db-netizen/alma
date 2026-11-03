import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

const mocks = vi.hoisted(() => ({ notify: vi.fn(), settings: { current: {} as Record<string, unknown> } }));

vi.mock('electron', () => ({ app: { setBadgeCount: vi.fn() }, BrowserWindow: { getFocusedWindow: () => null } }));
vi.mock('../main-window-ref', () => ({ bringMainWindowForward: vi.fn(), getMainWindow: () => null }));
vi.mock('../notifications-manager', () => ({ hasNotificationsManager: () => true, getNotificationsManager: () => ({ notify: mocks.notify }) }));
vi.mock('../database-sqlite', () => ({ databaseService: { getSettings: () => ({ settingsData: JSON.stringify(mocks.settings.current) }) } }));

const { showHerdrAlert } = await import('./desktop-alerts');

let n = 0;
const alert = (key: string, body = 'All tests pass.') => ({ key, title: 'Fix the build', body, cta: 'Open', path: '/agents/local/p1' });

describe('showHerdrAlert', () => {
    beforeEach(() => {
        vi.useFakeTimers();
        mocks.notify.mockReset();
        mocks.settings.current = {};
    });
    afterEach(() => {
        vi.advanceTimersByTime(10 * 60_000);
        vi.useRealTimers();
    });

    it('shows one toast however many windows report the change', () => {
        const key = `h:p${++n}:done`;
        showHerdrAlert(alert(key));
        showHerdrAlert(alert(key, 'Finished'));
        expect(mocks.notify).toHaveBeenCalledTimes(1);
    });

    it('does not repeat the same words when the status flaps back within minutes', () => {
        const key = `h:p${++n}:done`;
        showHerdrAlert(alert(key));
        vi.advanceTimersByTime(30_000);
        showHerdrAlert(alert(key));
        expect(mocks.notify).toHaveBeenCalledTimes(1);
        // A new turn that says something else is news.
        showHerdrAlert(alert(key, 'Deployed.'));
        expect(mocks.notify).toHaveBeenCalledTimes(2);
    });

    it('stays quiet when herdr notifications are turned off', () => {
        mocks.settings.current = { general: { herdrNotifications: false } };
        showHerdrAlert(alert(`h:p${++n}:blocked`));
        expect(mocks.notify).not.toHaveBeenCalled();
        mocks.settings.current = { general: { herdrNotifications: true } };
        showHerdrAlert(alert(`h:p${++n}:blocked`));
        expect(mocks.notify).toHaveBeenCalledTimes(1);
    });
});
