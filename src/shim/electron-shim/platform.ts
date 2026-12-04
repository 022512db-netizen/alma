// platform bridge — desktop returns 'darwin' | 'win32' | 'linux'; iOS adds 'ios'.
// The existing PlatformContext only special-cases darwin/win32/linux for window
// chrome, so returning 'ios' makes feature-gating possible without breaking
// existing isMac/isWindows/isLinux booleans (all false → safe fall-through).

export const platformShim = {
    get: () => Promise.resolve('ios' as string),
};
