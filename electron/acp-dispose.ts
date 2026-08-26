/**
 * Ending an ACP agent's life, for real.
 *
 * The provider has two teardown methods and they are not interchangeable:
 *
 *   cleanup()      → `if (this.config.persistSession) return;`  — a no-op for us
 *   forceCleanup() → kills the agent process
 *
 * Alma sets `persistSession: true` (sessions are meant to survive between
 * prompts), and every teardown path called `cleanup()`. So no ACP agent was
 * ever killed: not when a thread's session was cleaned up, not when the user
 * switched providers, not when the app quit. Agents accumulated one per
 * thread × provider for the lifetime of the app.
 *
 * `persistSession` says "do not tear this down between prompts". It cannot
 * also mean "never tear this down" — by the time we are removing the session
 * from the map, the decision to end it has already been made elsewhere.
 *
 * On Windows there is a second layer: ACP agents usually launch through an
 * `npx` / `.cmd` wrapper, so the direct child is the wrapper and killing it
 * orphans the node process doing the actual work. Those orphans outlive the
 * app. The tree has to be killed by pid.
 */
import { spawn } from 'node:child_process';

export interface AcpKillPlan {
    command: string;
    args: string[];
}

/**
 * The extra kill needed beyond the provider's own `.kill()`, or null when
 * that is enough. Separate from the doing so the decision can be asserted on
 * a platform this machine is not.
 */
export function planAcpKill(platform: NodeJS.Platform, pid: number | undefined | null): AcpKillPlan | null {
    if (typeof pid !== 'number' || !Number.isInteger(pid) || pid <= 0) return null;
    // /T takes the whole tree, /F does not ask. Without /T the wrapper dies and
    // the agent it started keeps running — the exact leak this exists for.
    if (platform === 'win32') return { command: 'taskkill', args: ['/pid', String(pid), '/T', '/F'] };
    return null;
}

/** Minimal shape of the provider instance we need; anything else is ignored. */
interface DisposableAcpProvider {
    cleanup?: () => void;
    forceCleanup?: () => void;
    agentProcess?: { pid?: number } | null;
}

export interface DisposeDeps {
    platform?: NodeJS.Platform;
    /** Injected for tests; defaults to a real detached taskkill. */
    run?: (plan: AcpKillPlan) => void;
    /** Injected for tests; defaults to process.kill. */
    signal?: (pid: number, sig: NodeJS.Signals) => void;
    /** Escalation delay before SIGKILL on POSIX. 0 disables the follow-up. */
    graceMs?: number;
    log?: (message: string) => void;
}

function defaultRun(plan: AcpKillPlan): void {
    try {
        spawn(plan.command, plan.args, { windowsHide: true, stdio: 'ignore' }).unref();
    } catch {
        // A kill we could not issue is not worth crashing teardown over.
    }
}

/**
 * Tear an ACP agent down and make sure nothing of it is left running.
 *
 * Order matters: read the pid BEFORE forceCleanup, which nulls `agentProcess`.
 * Everything is best-effort — teardown runs on quit paths, where throwing
 * would strand the remaining sessions.
 */
export function disposeAcpProvider(provider: unknown, deps: DisposeDeps = {}): void {
    const { platform = process.platform, run = defaultRun, signal = (pid, sig) => process.kill(pid, sig), graceMs = 2000, log = () => {} } = deps;

    const p = provider as DisposableAcpProvider | null;
    if (!p) return;

    const pid = p.agentProcess?.pid;

    try {
        // forceCleanup ignores persistSession — which is the point. cleanup()
        // is the one that quietly does nothing.
        if (typeof p.forceCleanup === 'function') p.forceCleanup();
        else if (typeof p.cleanup === 'function') p.cleanup();
    } catch (err) {
        log(`[ACP] forceCleanup threw: ${err instanceof Error ? err.message : String(err)}`);
    }

    const plan = planAcpKill(platform, pid);
    if (plan) {
        log(`[ACP] killing agent tree pid=${pid}`);
        run(plan);
        return;
    }

    // POSIX: the provider's SIGTERM is usually enough, but an agent ignoring it
    // would linger just as invisibly. Escalate once, and only if it is still there.
    if (typeof pid === 'number' && graceMs > 0) {
        const timer = setTimeout(() => {
            try {
                signal(pid, 'SIGKILL');
                log(`[ACP] agent pid=${pid} outlived SIGTERM — SIGKILLed`);
            } catch {
                // ESRCH: already gone, which is the outcome we wanted.
            }
        }, graceMs);
        // Never hold the event loop open for a kill that may not be needed.
        timer.unref?.();
    }
}
