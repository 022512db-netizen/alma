import { useCallback } from 'react';
import { useSettings } from '@/hooks/useSettings';
import { requestLayoutReset, resetLayoutUiSettings } from '@/lib/layoutReset';

/**
 * The "reset layout" action for in-window entry points (command palette).
 * One settings write covers both divider widths — two writers each saving
 * `{...settings.ui}` would race and the loser's field would be lost — and the
 * event lets the live widths and the non-persisted explorer width follow.
 */
export function useResetLayout(): () => void {
    const { settings, updateSettings } = useSettings();
    return useCallback(() => {
        if (settings) {
            updateSettings({ ui: resetLayoutUiSettings(settings.ui) }).catch(console.error);
        }
        requestLayoutReset();
    }, [settings, updateSettings]);
}
