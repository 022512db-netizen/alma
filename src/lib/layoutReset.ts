import { UI_SIDEBAR_WIDTH_DEFAULT } from '@/lib/ui-appearance-defaults';
import { ARTIFACT_PANEL_DEFAULTS } from '@/types/artifact';
import type { AppSettings } from '@/types';

/**
 * "Reset layout": put the two draggable dividers — the thread sidebar on the
 * left and the artifact sidebar on the right — back to their default widths,
 * so the stock two-column (sidebar + chat) and three-column (sidebar + chat +
 * artifact panel) proportions are one action away after a layout has been
 * dragged into a bad shape (Been).
 *
 * The widths are persisted settings, so a reset is a settings write; the
 * SidebarContext / ArtifactPanelContext providers sync their live widths from
 * `settings.ui`, which is what lets the settings window (a separate
 * BrowserWindow on macOS/Windows) reset the main window's layout too.
 *
 * The in-window entry points (divider double-click, command palette) also
 * dispatch `LAYOUT_RESET_EVENT` so state that is NOT persisted — the file
 * explorer sub-panel width inside the artifact sidebar — snaps back as well.
 */

export const LAYOUT_RESET_EVENT = 'alma:layout-reset';

export const LAYOUT_DEFAULT_WIDTHS = {
    sidebar: UI_SIDEBAR_WIDTH_DEFAULT,
    artifactPanel: ARTIFACT_PANEL_DEFAULTS.defaultWidth,
} as const;

/** The `settings.ui` patch that restores both divider widths. */
export function resetLayoutUiSettings(ui: AppSettings['ui']): AppSettings['ui'] {
    return { ...ui, sidebarWidth: LAYOUT_DEFAULT_WIDTHS.sidebar, artifactPanelWidth: LAYOUT_DEFAULT_WIDTHS.artifactPanel };
}

/** True when both persisted widths already sit at their defaults. */
export function isLayoutAtDefaults(ui: Pick<AppSettings['ui'], 'sidebarWidth' | 'artifactPanelWidth'> | undefined): boolean {
    if (!ui) return true;
    const artifactWidth = ui.artifactPanelWidth ?? LAYOUT_DEFAULT_WIDTHS.artifactPanel;
    return ui.sidebarWidth === LAYOUT_DEFAULT_WIDTHS.sidebar && artifactWidth === LAYOUT_DEFAULT_WIDTHS.artifactPanel;
}

/** Ask every layout owner in this window to return to its default geometry. */
export function requestLayoutReset(): void {
    window.dispatchEvent(new CustomEvent(LAYOUT_RESET_EVENT));
}

/** Subscribe to reset requests; returns the unsubscribe. */
export function onLayoutReset(handler: () => void): () => void {
    window.addEventListener(LAYOUT_RESET_EVENT, handler);
    return () => window.removeEventListener(LAYOUT_RESET_EVENT, handler);
}
