/**
 * The name a model picker shows for a stored model.
 *
 * Magpie writes each model's name into Alma as its own label, "<name> · <source>"
 * ("DeepSeek V4 Pro · OpenCode Go", "Fast · routing group"). A routing group
 * that reached Alma with no name of its own came out as " · routing group", so
 * three different groups showed as three identical rows with nothing before the
 * dot (X: @Orz_C). A name that is blank, or only the " · <source>" half, gets the
 * model id in its place: the group's own id ("fast" of group/fast) before
 * "· routing group", the whole id otherwise.
 *
 * Mirrored by server-go/internal/providers/displayname.go and the clients'
 * ModelInfo parsers (iOS, Android, desktop-native api).
 */
export function modelDisplayName(name: unknown, id: string): string {
    const n = typeof name === 'string' ? name.trim() : '';
    if (!n) return id;
    if (!n.startsWith('·')) return n;
    const source = n.slice(1).trim();
    if (!source) return id;
    const slash = id.lastIndexOf('/');
    const base = source.toLowerCase() === 'routing group' && slash >= 0 && slash < id.length - 1 ? id.slice(slash + 1) : id;
    return `${base} · ${source}`;
}
