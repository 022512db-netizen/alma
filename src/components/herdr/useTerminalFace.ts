import { useMemo } from 'react';
import useSWR from 'swr';
import { useSettings } from '@/hooks/useSettings';
import { settingsApiService } from '@/services';
import { TERMINAL_FONT_SIZE_DEFAULT, terminalFontStack } from '@/lib/herdr/terminalFace';

export interface TerminalFace {
    /** A CSS `font-family` stack. */
    fontFamily: string;
    /** The size set for terminals, in px. */
    fontSize: number;
    cursorBlink: boolean;
}

/** The face Settings → Terminal sets, with this computer's Nerd Fonts behind it. */
export function useTerminalFace(): TerminalFace {
    const { settings } = useSettings();
    const { data: installed } = useSWR<string[]>(['system-fonts'], () => settingsApiService.getSystemFonts(), {
        revalidateOnFocus: false,
        dedupingInterval: 60_000,
    });
    const family = settings?.terminal?.fontFamily;
    const size = settings?.terminal?.fontSize;
    const fontFamily = useMemo(() => terminalFontStack(family, installed ?? []), [family, installed]);
    return {
        fontFamily,
        fontSize: typeof size === 'number' && size >= 8 && size <= 24 ? size : TERMINAL_FONT_SIZE_DEFAULT,
        cursorBlink: settings?.terminal?.cursorBlink ?? true,
    };
}
