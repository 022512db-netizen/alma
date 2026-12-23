import { AsyncLocalStorage } from 'node:async_hooks';

/**
 * What Go adds to the environment of a Bash call Node runs for it (/turn/tool's
 * `bashEnv`): ALMA_BOT_ID, ALMA_TURN_TOKEN and ALMA_ROOM_ID, so `alma bot ask`
 * is known to come from the bot whose turn it is. Kept by async context, not by
 * tool call id: some models number their calls, so two turns can share an id.
 */
const store = new AsyncLocalStorage<Record<string, string>>();

export function withBashCallEnv<T>(env: unknown, run: () => T): T {
    if (!env || typeof env !== 'object' || Array.isArray(env)) return run();
    return store.run(Object.fromEntries(Object.entries(env).filter((e): e is [string, string] => typeof e[1] === 'string')), run);
}

export function bashCallEnv(): Record<string, string> {
    return store.getStore() ?? {};
}
