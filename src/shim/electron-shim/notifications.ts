// almaNotifications iOS shim — routes to Capacitor LocalNotifications.
//
// The desktop bridge exposes `notify(payload)` that schedules a system
// notification and emits `onClick`/`onAction` callbacks. On iOS we map this to
// @capacitor/local-notifications. Actions are limited to one default action
// per notification (the iOS default tap); custom action buttons require an
// action-group registration which we keep minimal.

import { LocalNotifications } from '@capacitor/local-notifications';

type AnyFn = (...args: unknown[]) => void;

interface NotifyPayload {
    id?: string | number;
    title?: string;
    body?: string;
    subtitle?: string;
    sound?: boolean | string;
    timeoutSec?: number;
    silent?: boolean;
    data?: Record<string, unknown>;
}

const clickListeners = new Set<AnyFn>();
const actionListeners = new Set<AnyFn>();
let registered = false;

async function ensurePermission(): Promise<boolean> {
    try {
        const status = await LocalNotifications.checkPermissions();
        if (status.display === 'granted') return true;
        const req = await LocalNotifications.requestPermissions();
        return req.display === 'granted';
    } catch {
        return false;
    }
}

async function registerOnce() {
    if (registered) return;
    registered = true;
    LocalNotifications.addListener('localNotificationActionPerformed', event => {
        const payload = { id: String(event.notification.id ?? ''), actionId: event.actionId };
        for (const fn of clickListeners) fn(payload);
        for (const fn of actionListeners) fn(payload);
    });
}

export const almaNotificationsShim = {
    /** ThemeContext calls this so the native macOS notifier inherits app theme.
     *  iOS LocalNotifications styling is system-driven, so we accept and ignore. */
    async setTheme(_payload: { mode: string; cssVars?: unknown; fontFamily?: string; fontSize?: number }): Promise<void> {
        /* noop on iOS */
    },
    async notify(payload: NotifyPayload): Promise<boolean> {
        const granted = await ensurePermission();
        if (!granted) return false;
        await registerOnce();
        const idNumber = numericId(payload.id);
        try {
            await LocalNotifications.schedule({
                notifications: [
                    {
                        id: idNumber,
                        title: payload.title ?? 'Alma',
                        body: payload.body ?? '',
                        sound: payload.silent ? undefined : 'default',
                        extra: payload.data,
                    },
                ],
            });
            return true;
        } catch (err) {
            console.error('[ios] LocalNotifications.schedule failed', err);
            return false;
        }
    },
    async close(id: string | number): Promise<void> {
        const idNumber = numericId(id);
        try {
            await LocalNotifications.cancel({ notifications: [{ id: idNumber }] });
        } catch {
            /* noop */
        }
    },
    onAction: (cb: AnyFn) => {
        actionListeners.add(cb);
        return () => actionListeners.delete(cb);
    },
    onClick: (cb: AnyFn) => {
        clickListeners.add(cb);
        return () => clickListeners.delete(cb);
    },
};

function numericId(value: string | number | undefined): number {
    if (typeof value === 'number') return value;
    if (!value) return Math.floor(Math.random() * 2 ** 31);
    let hash = 0;
    for (const ch of String(value)) {
        hash = (hash << 5) - hash + ch.charCodeAt(0);
        hash |= 0;
    }
    return Math.abs(hash) || 1;
}
