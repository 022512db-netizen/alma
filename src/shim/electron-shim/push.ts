// Push Notifications registration on iOS.
// Captures the APNs device token and dispatches it as a CustomEvent so the
// renderer can register the device with whatever notification fan-out the
// backend uses. The component side decides whether to display the token UI;
// this shim only handles the platform plumbing.

import { PushNotifications } from '@capacitor/push-notifications';

let initialized = false;

export async function registerPushNotifications(): Promise<{ ok: boolean; token?: string; error?: string }> {
    if (initialized) return { ok: true };
    try {
        const perm = await PushNotifications.requestPermissions();
        if (perm.receive !== 'granted') {
            return { ok: false, error: `permission ${perm.receive}` };
        }

        let resolveToken: (value: string) => void;
        const tokenPromise = new Promise<string>(r => {
            resolveToken = r;
        });

        await PushNotifications.addListener('registration', token => {
            initialized = true;
            window.dispatchEvent(new CustomEvent('alma:ios:apns-token', { detail: token.value }));
            resolveToken(token.value);
        });
        await PushNotifications.addListener('registrationError', err => {
            console.error('[ios] PushNotifications registration error', err);
        });
        await PushNotifications.addListener('pushNotificationReceived', notification => {
            window.dispatchEvent(new CustomEvent('alma:ios:push-received', { detail: notification }));
        });
        await PushNotifications.addListener('pushNotificationActionPerformed', action => {
            window.dispatchEvent(new CustomEvent('alma:ios:push-action', { detail: action }));
        });
        await PushNotifications.register();

        const token = await Promise.race([tokenPromise, new Promise<string>((_, reject) => setTimeout(() => reject(new Error('apns token timeout')), 10000))]);
        return { ok: true, token };
    } catch (err) {
        return { ok: false, error: err instanceof Error ? err.message : String(err) };
    }
}
