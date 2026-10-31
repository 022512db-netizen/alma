/**
 * Floating Alma notifications — a Littlebird-style overlay panel that sits in
 * the top-right corner of the cursor's display and renders self-styled cards
 * instead of going through the OS notification center.
 *
 * Types live here (under `src/`) so the renderer (`@/types/...`) and the
 * Electron main/preload (`../src/types/...`) share a single source of truth.
 */

export interface AlmaNotificationAction {
    /** Stable id passed back to onAction. */
    id: string;
    label: string;
    variant?: 'default' | 'destructive';
}

export interface AlmaNotificationStatus {
    label: string;
    /** `attention` is something waiting on the user; `done` is finished work. */
    tone?: 'attention' | 'done';
}

export interface AlmaNotification {
    /** Stable id; auto-assigned by the manager if omitted. */
    id: string;
    title: string;
    /** Where it comes from, in quiet text beside the title ("alma · hq"). */
    subtitle?: string;
    /** What happened, as a small dot and word at the right of the title row. */
    status?: AlmaNotificationStatus;
    message: string;
    /** Optional small CTA hint, shown while the card is hovered. */
    cta?: string;
    /** Optional buttons rendered along the bottom of the card. */
    actions?: AlmaNotificationAction[];
    /**
     * Auto-dismiss duration. Defaults to 5_000ms when omitted.
     * Pass `false` to keep the notification on screen until the user dismisses
     * it. Pass a number (ms) to override the default.
     */
    autoDismissMs?: number | false;
    /**
     * Optional dataURL or absolute path/URL for the icon. When omitted the
     * notification renders a generic Alma badge.
     */
    iconDataUrl?: string;
}

/** IPC channel names — kept in one place so main/preload/renderer can't drift. */
export const AlmaNotificationChannels = {
    /** main → renderer: a new notification is now the active one. */
    Show: 'alma-notification:show',
    /** renderer → main: this notification has finished animating in. */
    Presented: 'alma-notification:presented',
    /** renderer → main: dismiss the active notification (animate out, advance queue). */
    Dismiss: 'alma-notification:dismiss',
    /** renderer → main: dismiss the active notification AND clear the queue. */
    ClearAll: 'alma-notification:clear-all',
    /** renderer → main: an action button was tapped. */
    Action: 'alma-notification:action',
    /** renderer → main: the body of the card was clicked. */
    Click: 'alma-notification:click',
    /** main → renderer: queue length (excluding the active notification). */
    QueueChanged: 'alma-notification:queue-changed',
    /** renderer → main: enable/disable mouse pass-through on the panel. */
    SetClickThrough: 'alma-notification:set-clickthrough',
    /** renderer → main: the card's layout rect in the panel (null when gone). */
    SetCardRect: 'alma-notification:set-card-rect',
} as const;

export type AlmaNotificationChannel = (typeof AlmaNotificationChannels)[keyof typeof AlmaNotificationChannels];
