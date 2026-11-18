// The `ignorePatterns` of a workspace's `.alma-snapshots/config.json`, as
// gitignore-style globs. SnapshotService wrote the file with defaults on
// first use and never read it back, so a pattern a user added there (to keep
// a large data folder out of every snapshot) did nothing (Discord: Asty).
//
// Semantics, those of .gitignore minus negation:
// - `*` matches within one path segment, `?` one character, `[...]` a class;
//   `**` matches any number of segments (`a/**`, `**/b`, `a/**/b`).
// - A pattern without a slash (a trailing one aside) matches a file or
//   folder of that name at any depth (`*.log`, `secret`).
// - A pattern with one is anchored to the workspace root (`data/raw`,
//   `/build`, `data/**`).
// - A match on a folder ignores everything under it, so `data/**` keeps the
//   scan out of `data` itself.
// - `!negations`, empty strings and `#comments` are skipped.
export function compileIgnoreGlob(raw: unknown): RegExp | null {
    if (typeof raw !== 'string') return null;
    let pattern = raw.trim();
    if (!pattern || pattern.startsWith('#') || pattern.startsWith('!')) return null;
    pattern = pattern.replace(/\\/g, '/').replace(/\/+$/, '');
    if (!pattern) return null;
    const anchored = pattern.includes('/');
    // `dir/**` matches `dir` itself too: ignoring a folder skips its subtree.
    pattern = pattern.replace(/\/\*\*$/, '');
    pattern = pattern.replace(/^\/+/, '');
    if (!pattern || pattern === '**') return /^/;

    let re = '';
    for (let i = 0; i < pattern.length; i++) {
        const c = pattern[i];
        if (c === '*') {
            if (pattern[i + 1] === '*') {
                const atStart = i === 0 || pattern[i - 1] === '/';
                const atEnd = i + 2 === pattern.length || pattern[i + 2] === '/';
                if (atStart && atEnd) {
                    // `**/` → any number of leading segments (none included).
                    if (pattern[i + 2] === '/') {
                        re += '(?:.*/)?';
                        i += 2;
                    } else {
                        re += '.*';
                        i += 1;
                    }
                    continue;
                }
                i += 1; // `a**b` is `a*b`
            }
            re += '[^/]*';
        } else if (c === '?') {
            re += '[^/]';
        } else if (c === '[') {
            const end = pattern.indexOf(']', i + 2);
            if (end < 0) {
                re += '\\[';
            } else {
                let cls = pattern.slice(i + 1, end).replace(/\\/g, '\\\\');
                if (cls.startsWith('!')) cls = `^${cls.slice(1)}`;
                re += `[${cls}]`;
                i = end;
            }
        } else {
            re += c.replace(/[.+^${}()|\\]/g, '\\$&');
        }
    }
    return new RegExp(`${anchored ? '^' : '(?:^|/)'}${re}(?:/|$)`);
}

/** compileIgnoreGlob over a config's ignorePatterns (anything else is no patterns). */
export function compileIgnoreGlobs(patterns: unknown): RegExp[] {
    if (!Array.isArray(patterns)) return [];
    return patterns.map(compileIgnoreGlob).filter((re): re is RegExp => re !== null);
}
