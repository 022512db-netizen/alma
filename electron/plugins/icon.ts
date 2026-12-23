/**
 * Plugin icons are SVG markup, which the client draws in the theme's colours.
 * Anything else (an emoji, a file path, an icon's name) would show as a blank
 * button, so the call says so instead.
 */
export function requireSVG(what: string, icon: unknown): asserts icon is string {
    if (typeof icon !== 'string' || !/<svg[\s>]/i.test(icon)) {
        throw new Error(`${what} takes its icon as SVG markup: '<svg viewBox="0 0 24 24" …>…</svg>'`);
    }
}
