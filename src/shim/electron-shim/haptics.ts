// Lightweight wrapper over @capacitor/haptics. The renderer accesses it
// through window.almaHaptics so non-iOS builds can fall back to noop.

import { Haptics, ImpactStyle, NotificationType } from '@capacitor/haptics';

type Intensity = 'light' | 'medium' | 'heavy';

const STYLE_MAP: Record<Intensity, ImpactStyle> = {
    light: ImpactStyle.Light,
    medium: ImpactStyle.Medium,
    heavy: ImpactStyle.Heavy,
};

export const hapticsShim = {
    async impact(intensity: Intensity = 'light'): Promise<void> {
        try {
            await Haptics.impact({ style: STYLE_MAP[intensity] });
        } catch {
            /* unsupported on simulator etc. */
        }
    },
    async selection(): Promise<void> {
        try {
            await Haptics.selectionStart();
            await Haptics.selectionEnd();
        } catch {
            /* noop */
        }
    },
    async notify(kind: 'success' | 'warning' | 'error' = 'success'): Promise<void> {
        try {
            await Haptics.notification({
                type: kind === 'success' ? NotificationType.Success : kind === 'warning' ? NotificationType.Warning : NotificationType.Error,
            });
        } catch {
            /* noop */
        }
    },
};
