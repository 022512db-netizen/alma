/**
 * Linux notifications go through the desktop's own notification daemon
 * (freedesktop D-Bus: mako, swaync, dunst, GNOME Shell, KDE Plasma …).
 * Alma's floating BrowserWindow card looked foreign there — a tiling
 * compositor such as Hyprland places it like any other window and it ignores
 * the user's notification theme and do-not-disturb (Discord report from an
 * Omarchy/Hyprland user).
 */
import { Notification, nativeImage } from 'electron';
import { randomUUID } from 'node:crypto';
import type { AlmaNotification } from '../src/types/notification';

export interface LinuxNotificationInput extends Omit<AlmaNotification, 'id'> {
    id?: string;
    onClick?: () => void;
    onDismiss?: () => void;
    onPresented?: () => void;
}

/** Whether to hand notifications to the system daemon instead of drawing our own card. */
export function shouldUseLinuxSystemNotifications(
    platform: NodeJS.Platform = process.platform,
    env: Record<string, string | undefined> = process.env
): boolean {
    // Same escape hatch as the macOS native path: =0 forces Alma's own card.
    return platform === 'linux' && env.ALMA_NATIVE_NOTIFICATIONS !== '0';
}

/** The fields handed to Electron's Notification; the CTA has no slot of its own there. */
export function linuxNotificationOptions(input: LinuxNotificationInput): { title: string; body: string; timeoutType: 'default' | 'never' } {
    return {
        title: input.title,
        body: input.message,
        // The daemon owns timing; only "stay until dismissed" is worth passing on.
        timeoutType: input.autoDismissMs === false ? 'never' : 'default',
    };
}

export class LinuxSystemNotifications {
    // Held so the Notification objects are not collected before their click/close events fire.
    private live = new Map<string, Notification>();

    static isAvailable(): boolean {
        return Notification.isSupported();
    }

    notify(input: LinuxNotificationInput): string {
        const id = input.id ?? randomUUID();
        let icon: Electron.NativeImage | undefined;
        if (input.iconDataUrl?.startsWith('data:')) {
            try {
                icon = nativeImage.createFromDataURL(input.iconDataUrl);
            } catch {
                // A bad icon must not cost the notification; the daemon shows its default.
            }
        }
        const notification = new Notification({ ...linuxNotificationOptions(input), ...(icon ? { icon } : {}) });
        notification.on('show', () => input.onPresented?.());
        notification.on('click', () => {
            this.live.delete(id);
            input.onClick?.();
        });
        notification.on('close', () => {
            if (this.live.delete(id)) input.onDismiss?.();
        });
        this.live.set(id, notification);
        notification.show();
        return id;
    }

    clearAll(): void {
        const open = [...this.live.values()];
        this.live.clear();
        for (const notification of open) notification.close();
    }
}
