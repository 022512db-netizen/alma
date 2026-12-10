/**
 * G6 (server-go/PLAN.md "G6: turn entry"): what Node tells the Go server so
 * Go's /ws/threads can serve a turn-entry frame itself.
 *
 * G6a: a stop_generation for a thread with no generation is Go's (the reset
 * path, server-go internal/threads/idlestop.go). Node's stop does Node-only
 * work for a thread while startup recovery resumes its subagents or a Go
 * turn's finish tail is open; each such change is pushed as
 * `{op:'stop_hold', threadId, held}` (and the whole set at connect), so Go
 * leaves those stops to Node.
 */

/** A Map whose key additions and removals reach a listener (after the change). */
export class NotifyingMap<K, V> extends Map<K, V> {
    private readonly listener: ((key: K) => void) | undefined;

    constructor(listener: (key: K) => void) {
        super();
        this.listener = listener;
    }

    override set(key: K, value: V): this {
        const had = this.has(key);
        super.set(key, value);
        if (!had) this.listener?.(key);
        return this;
    }

    override delete(key: K): boolean {
        const had = super.delete(key);
        if (had) this.listener?.(key);
        return had;
    }

    override clear(): void {
        for (const key of Array.from(this.keys())) this.delete(key);
    }
}

/**
 * G6b: Go's plugin gate for a claimed send (server-go idlestop.go's
 * pluginGate: whether a plugin may take part in the turn), logged against
 * Node's registry. Go saying no plugin while Node has one that may take part
 * is a DISAGREES line (the wide set counts them: there must be none).
 * turnPlugins are those (pluginsInTurn): since G46 a dormant plugin (one
 * whose activation made no live call: no hook, tool or UI, such as an auth
 * plugin that only registers a provider) takes part only through a
 * plugin: model, so Go rightly leaves it out. Returns the line.
 */
export function logPluginGate(threadId: string, model: string, goSays: boolean, turnPlugins: string[], log: (line: string) => void = console.log): string {
    let line = `[PluginGate] thread ${threadId} (${model}): Go says ${goSays ? 'plugins may take part' : 'no plugin takes part'}`;
    if (!goSays && turnPlugins.length > 0) line += ` — DISAGREES: Node has plugin(s) that may take part: ${turnPlugins.join(', ')}`;
    log(line);
    return line;
}

/**
 * The enabled plugins that may take part in a turn on model, as Go's
 * plugins.Set.TouchesTurn reads them: one with a live call (context.ts
 * markPluginLive: a hook, a tool, UI), or any on a plugin: model.
 */
export function pluginsInTurn(model: string, enabled: string[], liveUsesOf: (id: string) => string[]): string[] {
    if (model.startsWith('plugin:')) return enabled;
    return enabled.filter(id => liveUsesOf(id).length > 0);
}
