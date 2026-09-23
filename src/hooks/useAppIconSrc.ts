import almaLogo from '@/../public/AppIcons/alma.png';
import almaAlt1Logo from '@/../public/AppIcons/alma-alt1.png';
import type { AppSettings } from '@/types';
import { useSettings } from './useSettings';

export type AppIconKey = NonNullable<AppSettings['general']['appIcon']>;

export const APP_ICON_SOURCES: Record<AppIconKey, string> = {
    default: almaLogo,
    alt1: almaAlt1Logo,
};

/** The Alma logo the user picked in Settings → App icon, for in-app artwork. */
export function useAppIconSrc(): string {
    const { settings } = useSettings();
    return APP_ICON_SOURCES[settings?.general?.appIcon ?? 'default'] ?? almaLogo;
}
