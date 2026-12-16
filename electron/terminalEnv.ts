/**
 * The environment for a terminal Alma opens.
 *
 * Terminal.app and iTerm give their shells a UTF-8 locale (LANG); an app
 * started from the Dock or Finder has none, and so neither did Alma's
 * terminals. In the C locale `ls` and friends print every non-ASCII byte as
 * `?`, so Chinese file names showed as `????` (Discord: ylorn). When nothing
 * picks a UTF-8 character set, the terminal gets en_US.UTF-8. A locale the
 * user chose through LC_ALL is left alone.
 */
export function terminalEnv(base: NodeJS.ProcessEnv): NodeJS.ProcessEnv {
    const env: NodeJS.ProcessEnv = { ...base, TERM: 'xterm-256color' };
    // Never pass Alma's LaunchServices bundle id into interactive shells; on
    // macOS 27+ unbundled child tools (osascript, Python, etc.) inherit it and
    // flash extra Alma icons in the Dock.
    delete env.__CFBundleIdentifier;
    if (env.LC_ALL) return env;
    const ctype = env.LC_CTYPE || env.LANG || '';
    if (/utf-?8/i.test(ctype)) return env;
    const lang = env.LANG && /^[a-z]{2,3}_[A-Z]{2}/.test(env.LANG) ? env.LANG.replace(/\..*$/, '').replace(/@.*$/, '') : 'en_US';
    env.LANG = `${lang}.UTF-8`;
    if (env.LC_CTYPE) env.LC_CTYPE = `${lang}.UTF-8`;
    return env;
}
