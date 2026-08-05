/**
 * When the agent last issued a Computer-Use action.
 *
 * Its own module on purpose: the PIP session logic and the capture pump both
 * need it, and importing it from either of them would make those two modules
 * circular — a cycle that survives typechecking but gets fragile once the
 * bundler code-splits them into separate chunks.
 *
 * The capture pump yields around this timestamp: the pump and the agent's
 * automation share ONE Swift daemon, so a fast screenshot loop starves the AX
 * traversals the agent actually needs.
 */

let lastActionAt = 0;

export function markComputerUseAction(): void {
    lastActionAt = Date.now();
}

export function msSinceLastComputerUseAction(): number {
    return lastActionAt === 0 ? Number.POSITIVE_INFINITY : Date.now() - lastActionAt;
}
