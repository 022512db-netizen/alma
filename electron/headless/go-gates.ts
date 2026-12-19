/**
 * The Go alma-server starts this server as its child and tells it, with
 * ALMA_GO_* variables, which parts Go runs itself (ALMA_GO_HERDR=1: herdr's
 * routes are Go's, so none are mounted here). Every child gets
 * ALMA_GO_BRIDGE_SECRET with them. A server started without that secret has
 * no Go in front of it — the desktop app's bundled-Node fallback, a server
 * the user runs — and a gate it inherited anyway (from a shell or app that
 * an Alma server had spawned) left it answering herdr's calls with the
 * catch-all 404 "Route not found" (Discord: Sloan, creating a workspace).
 * Without the secret, every ALMA_GO_* variable is dropped.
 */
export function dropStrayGoGates(env: Record<string, string | undefined>): string[] {
    if (env.ALMA_GO_BRIDGE_SECRET) return [];
    const dropped = Object.keys(env).filter(k => k.startsWith('ALMA_GO_'));
    for (const k of dropped) delete env[k];
    if (dropped.length) console.warn(`[alma-server] no Go server in front: ignoring ${dropped.join(', ')}`);
    return dropped;
}
