import type { Pluggable } from 'unified';

/**
 * Strikethrough options shared by every Markdown surface.
 *
 * `singleTilde: false`: only `~~text~~` is strikethrough. A single `~` marks a
 * range or "about" in Chinese and Japanese prose (`1~2 天`, `~5 分钟`), and two
 * of them on one line used to strike out the text between them.
 */
export const GFM_OPTIONS = { singleTilde: false } as const;

/**
 * Streamdown's default remark plugins that parse strikethrough: remark-gfm and
 * remark-cjk-friendly-gfm-strikethrough. Each accepts `singleTilde`, and each
 * strikes through single tildes on its own when left at its default.
 */
const STRIKETHROUGH_PLUGIN_KEYS = new Set(['gfm', 'cjkFriendlyGfmStrikethrough']);

/** A `defaultRemarkPlugins` entry with GFM_OPTIONS applied when it parses strikethrough. */
export function withGfmOptions(key: string, plugin: Pluggable): Pluggable {
    if (!STRIKETHROUGH_PLUGIN_KEYS.has(key)) return plugin;
    if (Array.isArray(plugin)) {
        const [fn, options] = plugin;
        return [fn, { ...(options && typeof options === 'object' ? options : {}), ...GFM_OPTIONS }] as Pluggable;
    }
    return [plugin, GFM_OPTIONS] as Pluggable;
}
