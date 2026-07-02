/**
 * ACP Utilities (backward-compatible shim)
 *
 * The real launch-resolution logic now lives in `acp-launch.ts` (centralised,
 * Lody-style: PATH resolution → `npx -y` auto-fetch fallback + env building).
 * This module re-exports the pieces existing call sites import, so nothing had
 * to change its import path while `resolveAcpSpawn` transparently gained the
 * npx fallback + Windows spawn normalisation.
 *
 * New code should import from `./acp-launch` directly.
 */

export { resolveAcpCommand, resolveAcpSpawn } from './acp-launch';

/**
 * @deprecated Use resolveAcpCommand instead. This alias exists for backward compatibility.
 */
export { resolveAcpCommand as resolveWindowsAcpCommand } from './acp-launch';
