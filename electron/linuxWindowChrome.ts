/**
 * Tiling compositors (Hyprland, sway, i3, niri…) place, size and close
 * windows by keyboard; the app's own minimize/maximize/close cluster does
 * nothing useful there, and with the artifact dock open its × sits right next
 * to it (Discord: Alex on Hyprland). Hide the cluster by default on those
 * desktops. `ALMA_WINDOW_CONTROLS=show|hide` overrides the detection.
 */
type Env = Record<string, string | undefined>;

const TILING_DESKTOP =
    /\b(hyprland|sway|i3|niri|river|bspwm|dwm|dwl|qtile|awesome|xmonad|herbstluftwm|wayfire|leftwm|spectrwm|swayfx|miracle-wm|cosmic-tiling)\b/i;

export function linuxUsesTilingWm(env: Env = process.env): boolean {
    if (env.HYPRLAND_INSTANCE_SIGNATURE || env.SWAYSOCK || env.I3SOCK || env.NIRI_SOCKET) return true;
    const desktop = [env.XDG_CURRENT_DESKTOP, env.XDG_SESSION_DESKTOP, env.DESKTOP_SESSION].filter(Boolean).join(':');
    return TILING_DESKTOP.test(desktop.replace(/[:;]/g, ' '));
}

export function shouldHideWindowControls(platform: NodeJS.Platform = process.platform, env: Env = process.env): boolean {
    const override = env.ALMA_WINDOW_CONTROLS?.trim().toLowerCase();
    if (override === 'show') return false;
    if (override === 'hide') return platform !== 'darwin';
    return platform === 'linux' && linuxUsesTilingWm(env);
}
