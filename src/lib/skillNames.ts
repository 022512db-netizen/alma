/**
 * Display names for a list of skill ids.
 *
 * A skill id is a hash of the skill's absolute path, so the same bundled skill
 * has one id in the packaged app and another under `pnpm dev`, and a skill
 * that was renamed or removed has no id at all. The catalog is tried first;
 * the names persisted next to the ids (index-aligned) cover everything the
 * catalog cannot, and the raw id is the last resort.
 */
export function resolveSkillNames(
    ids: readonly string[],
    catalog: ReadonlyArray<{ id: string; name: string }>,
    persistedIds?: readonly string[],
    persistedNames?: readonly string[]
): string[] {
    const aligned =
        persistedIds &&
        persistedNames &&
        persistedIds.length === persistedNames.length &&
        persistedIds.length === ids.length &&
        persistedIds.every((id, i) => id === ids[i]);
    return ids.map((id, i) => catalog.find(s => s.id === id)?.name || (aligned ? persistedNames[i] : undefined) || id);
}
