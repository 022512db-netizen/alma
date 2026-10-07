import { describe, expect, it, vi } from 'vitest';

const { created, FakeNotification } = vi.hoisted(() => {
    const created: InstanceType<typeof FakeNotification>[] = [];
    class FakeNotification {
        handlers = new Map<string, () => void>();
        shown = false;
        closed = false;
        icon: unknown;
        constructor(public options: unknown) {
            created.push(this);
        }
        on(event: string, handler: () => void) {
            this.handlers.set(event, handler);
        }
        emit(event: string) {
            this.handlers.get(event)?.();
        }
        show() {
            this.shown = true;
        }
        close() {
            this.closed = true;
            this.emit('close');
        }
        static isSupported() {
            return true;
        }
    }
    return { created, FakeNotification };
});

vi.mock('electron', () => ({ Notification: FakeNotification, nativeImage: { createFromDataURL: vi.fn() } }));

import { LinuxSystemNotifications, linuxNotificationOptions, shouldUseLinuxSystemNotifications } from './notifications-linux';

describe('Linux system notifications', () => {
    it('is used on Linux unless the escape hatch is set', () => {
        expect(shouldUseLinuxSystemNotifications('linux', {})).toBe(true);
        expect(shouldUseLinuxSystemNotifications('linux', { ALMA_NATIVE_NOTIFICATIONS: '0' })).toBe(false);
        expect(shouldUseLinuxSystemNotifications('win32', {})).toBe(false);
        expect(shouldUseLinuxSystemNotifications('darwin', {})).toBe(false);
    });

    it('maps title, body and a sticky notification', () => {
        expect(linuxNotificationOptions({ title: 'T', message: 'M' })).toEqual({ title: 'T', body: 'M', timeoutType: 'default' });
        expect(linuxNotificationOptions({ title: 'T', message: 'M', autoDismissMs: false }).timeoutType).toBe('never');
    });

    it('routes click and close to the caller once', () => {
        const impl = new LinuxSystemNotifications();
        const onClick = vi.fn();
        const onDismiss = vi.fn();
        impl.notify({ title: 'Reply', message: 'Done', onClick, onDismiss });
        const n = created.at(-1)!;
        expect(n.shown).toBe(true);
        n.emit('click');
        n.emit('close');
        expect(onClick).toHaveBeenCalledTimes(1);
        // A clicked notification closing afterwards is not a dismissal.
        expect(onDismiss).not.toHaveBeenCalled();

        impl.notify({ title: 'Mail', message: '1 new', onDismiss });
        created.at(-1)!.emit('close');
        expect(onDismiss).toHaveBeenCalledTimes(1);
    });

    it('closes everything still on screen', () => {
        const impl = new LinuxSystemNotifications();
        impl.notify({ title: 'a', message: 'a' });
        impl.notify({ title: 'b', message: 'b' });
        const [a, b] = created.slice(-2);
        impl.clearAll();
        expect(a.closed && b.closed).toBe(true);
    });
});
