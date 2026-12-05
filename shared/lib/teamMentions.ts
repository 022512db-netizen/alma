/**
 * `@Name` addressing in team posts. Names are display names, so they may
 * carry spaces and any script; the whole name is matched at an `@`, case-
 * insensitively, and a longer word must not count ("@Been" is not "@Ben").
 * CJK has no word boundary — "@张三明天" still addresses 张三.
 */
export function mentionsName(text: string, name: string): boolean {
    const target = name.trim();
    if (!target || !text) return false;
    const escaped = target.replace(/[.*+?^${}()|[\]\\]/g, '\\$&');
    const tail = /[㐀-鿿]$/u.test(target) ? '' : '(?![\\p{L}\\p{N}_])';
    return new RegExp(`(^|[^\\p{L}\\p{N}_])@${escaped}${tail}`, 'iu').test(text);
}
