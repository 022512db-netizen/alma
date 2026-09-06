/**
 * Plan Weave — file-backed task-graph engine for long-running agent workflows.
 *
 * Inspired by PlanWeave (github.com/GaosCode/PlanWeave): a plan is a DAG of
 * tasks, each decomposed into implementation and review blocks. Agents claim
 * one work item at a time, submit reports, and review gates can send work back
 * through a feedback/rework loop. Everything lives as inspectable files under
 * `<workspace>/.alma/plan/` so runs survive restarts and can be audited or
 * hand-repaired.
 *
 * This module is pure engine: no HTTP, no Electron. The server exposes it via
 * /api/plan/* and the `alma plan` CLI drives it through those routes (skill-first:
 * agents only ever touch it through Bash + CLI).
 *
 * Layout:
 *   .alma/plan/plan.json     — manifest (goal, tasks, blocks, dependencies)
 *   .alma/plan/state.json    — runtime state (statuses, current claim, feedback)
 *   .alma/plan/results/<taskId>/<blockId>.run-N.md      — implementation reports
 *   .alma/plan/results/<taskId>/<blockId>.review-N.md   — review notes
 *   .alma/plan/results/<taskId>/FB-N.md / FB-N.resolution.md — feedback loop
 */

import * as fs from 'fs';
import * as path from 'path';

// ── Types ───────────────────────────────────────────────────────────

export type PlanBlockType = 'implementation' | 'review';

export interface PlanBlock {
    id: string;
    type: PlanBlockType;
    title: string;
    /** What the executing agent must do. Rendered into the claim packet. */
    instructions: string;
    /** Block ids within the same task that must be done first. */
    deps?: string[];
    /** Review blocks only: how many needs_changes cycles before force-completing. */
    maxReviewCycles?: number;
    /** Advisory routing hint for the coordinator (e.g. a subagent type). */
    agent?: string;
}

export interface PlanTask {
    id: string;
    title: string;
    description?: string;
    /** Acceptance criteria — shown to implementers and reviewers. */
    acceptance?: string[];
    /** Task ids that must be fully done first. */
    deps?: string[];
    agent?: string;
    blocks: PlanBlock[];
}

export interface PlanManifest {
    version: 'alma-plan/v1';
    /** Thread that created this plan. Internal metadata; never accepted from plan input. */
    ownerThreadId?: string;
    title: string;
    goal: string;
    createdAt: string;
    updatedAt: string;
    tasks: PlanTask[];
}

export type BlockStatus = 'pending' | 'ready' | 'in_progress' | 'done' | 'blocked';
export type TaskStatus = 'pending' | 'ready' | 'in_progress' | 'done';
export type ReviewVerdict = 'passed' | 'needs_changes';
export type BlockOutcome = 'passed' | 'max_cycles';

export interface BlockRuntime {
    status: BlockStatus;
    /** Number of implementation runs submitted. */
    runs: number;
    /** Review blocks: needs_changes cycles consumed. */
    cycles: number;
    outcome?: BlockOutcome;
    blockedReason?: string;
    updatedAt?: string;
}

export interface PlanFeedback {
    id: string;
    /** Review block ref (T:R) that produced this feedback. */
    sourceRef: string;
    content: string;
    status: 'open' | 'resolved';
    createdAt: string;
    resolvedAt?: string;
}

export interface PlanCurrent {
    kind: 'block' | 'feedback';
    /** Block ref for kind=block, feedback id for kind=feedback. */
    id: string;
    claimedAt: string;
}

export interface PlanState {
    blocks: Record<string, BlockRuntime>;
    current: PlanCurrent | null;
    feedback: PlanFeedback[];
    updatedAt: string;
}

export interface PlanSnapshotBlock {
    ref: string;
    id: string;
    type: PlanBlockType;
    title: string;
    status: BlockStatus;
    runs: number;
    cycles: number;
    maxReviewCycles?: number;
    outcome?: BlockOutcome;
    blockedReason?: string;
}

export interface PlanSnapshotTask {
    id: string;
    title: string;
    status: TaskStatus;
    deps: string[];
    blocks: PlanSnapshotBlock[];
}

export interface PlanSnapshot {
    exists: boolean;
    workspacePath: string;
    ownerThreadId?: string;
    title?: string;
    goal?: string;
    tasks: PlanSnapshotTask[];
    current: PlanCurrent | null;
    openFeedback: PlanFeedback | null;
    progress: { done: number; total: number };
    createdAt?: string;
    updatedAt?: string;
}

export type ClaimResult =
    | { kind: 'block'; ref: string; blockType: PlanBlockType; agent?: string; packet: string; alreadyClaimed: boolean }
    | { kind: 'feedback'; feedbackId: string; agent?: string; packet: string; alreadyClaimed: boolean }
    | { kind: 'none'; reason: string };

export class PlanWeaveError extends Error {
    readonly statusCode: number;
    constructor(message: string, statusCode = 400) {
        super(message);
        this.name = 'PlanWeaveError';
        this.statusCode = statusCode;
    }
}

// ── Change notification (server broadcasts plan_update) ─────────────

type PlanChangeCallback = (workspacePath: string) => void;
let onPlanChangeCallback: PlanChangeCallback | null = null;

export function setPlanChangeCallback(callback: PlanChangeCallback | null): void {
    onPlanChangeCallback = callback;
}

function notifyChange(rootDir: string): void {
    if (onPlanChangeCallback) {
        try {
            onPlanChangeCallback(rootDir);
        } catch (error) {
            console.error('[PlanWeave] change callback failed:', error);
        }
    }
}

// ── Storage helpers ─────────────────────────────────────────────────

const PLAN_DIRNAME = path.join('.alma', 'plan');

function planDir(rootDir: string): string {
    return path.join(rootDir, PLAN_DIRNAME);
}

function manifestPath(rootDir: string): string {
    return path.join(planDir(rootDir), 'plan.json');
}

function statePath(rootDir: string): string {
    return path.join(planDir(rootDir), 'state.json');
}

function resultsDir(rootDir: string): string {
    return path.join(planDir(rootDir), 'results');
}

/**
 * Walk up from `dir` looking for an existing plan (like git discovers .git).
 * Returns the directory containing `.alma/plan/plan.json`, or null.
 */
export function findPlanRoot(dir: string): string | null {
    let current = path.resolve(dir);
    for (let i = 0; i < 32; i++) {
        if (fs.existsSync(manifestPath(current))) return current;
        const parent = path.dirname(current);
        if (parent === current) break;
        current = parent;
    }
    return null;
}

function writeJson(filePath: string, value: unknown): void {
    fs.mkdirSync(path.dirname(filePath), { recursive: true });
    const tmp = `${filePath}.tmp`;
    fs.writeFileSync(tmp, JSON.stringify(value, null, 2) + '\n', 'utf-8');
    fs.renameSync(tmp, filePath);
}

function readJson<T>(filePath: string): T | null {
    try {
        return JSON.parse(fs.readFileSync(filePath, 'utf-8')) as T;
    } catch {
        return null;
    }
}

function loadManifest(rootDir: string): PlanManifest | null {
    return readJson<PlanManifest>(manifestPath(rootDir));
}

function loadState(rootDir: string): PlanState {
    return (
        readJson<PlanState>(statePath(rootDir)) ?? {
            blocks: {},
            current: null,
            feedback: [],
            updatedAt: new Date().toISOString(),
        }
    );
}

function saveState(rootDir: string, state: PlanState): void {
    state.updatedAt = new Date().toISOString();
    writeJson(statePath(rootDir), state);
}

// ── Refs ────────────────────────────────────────────────────────────

export function makeRef(taskId: string, blockId: string): string {
    return `${taskId}:${blockId}`;
}

export function parseRef(ref: string): { taskId: string; blockId: string } {
    const idx = ref.indexOf(':');
    if (idx <= 0 || idx === ref.length - 1) {
        throw new PlanWeaveError(`Invalid block ref "${ref}" — expected "<taskId>:<blockId>" (e.g. T1:B1)`);
    }
    return { taskId: ref.slice(0, idx), blockId: ref.slice(idx + 1) };
}

function findBlock(manifest: PlanManifest, ref: string): { task: PlanTask; block: PlanBlock } {
    const { taskId, blockId } = parseRef(ref);
    const task = manifest.tasks.find(t => t.id === taskId);
    if (!task) throw new PlanWeaveError(`Unknown task "${taskId}" in ref "${ref}"`, 404);
    const block = task.blocks.find(b => b.id === blockId);
    if (!block) throw new PlanWeaveError(`Unknown block "${blockId}" in task "${taskId}"`, 404);
    return { task, block };
}

// ── Validation ──────────────────────────────────────────────────────

const ID_PATTERN = /^[A-Za-z0-9][A-Za-z0-9_-]*$/;

function detectCycle(ids: string[], depsOf: (id: string) => string[]): string[] | null {
    const visiting = new Set<string>();
    const done = new Set<string>();
    const stack: string[] = [];
    const visit = (id: string): string[] | null => {
        if (done.has(id)) return null;
        if (visiting.has(id)) return [...stack.slice(stack.indexOf(id)), id];
        visiting.add(id);
        stack.push(id);
        for (const dep of depsOf(id)) {
            const cycle = visit(dep);
            if (cycle) return cycle;
        }
        stack.pop();
        visiting.delete(id);
        done.add(id);
        return null;
    };
    for (const id of ids) {
        const cycle = visit(id);
        if (cycle) return cycle;
    }
    return null;
}

/** Validate a manifest-shaped object. Throws PlanWeaveError with all problems listed. */
export function validateManifest(input: unknown): PlanManifest {
    const errors: string[] = [];
    const m = (typeof input === 'object' && input !== null ? input : {}) as Partial<PlanManifest>;

    if (!m.title || typeof m.title !== 'string') errors.push('plan.title is required (short name for the plan)');
    if (!m.goal || typeof m.goal !== 'string') errors.push('plan.goal is required (what "done" means overall)');
    const tasks = Array.isArray(m.tasks) ? m.tasks : [];
    if (tasks.length === 0) errors.push('plan.tasks must be a non-empty array');

    const taskIds = new Set<string>();
    for (const task of tasks) {
        const tid = typeof task?.id === 'string' ? task.id : '';
        if (!tid || !ID_PATTERN.test(tid)) {
            errors.push(`task id "${tid}" is invalid — use letters/digits/-/_ (e.g. "T1")`);
            continue;
        }
        if (taskIds.has(tid)) errors.push(`duplicate task id "${tid}"`);
        taskIds.add(tid);
        if (!task.title || typeof task.title !== 'string') errors.push(`task ${tid}: title is required`);

        const blocks = Array.isArray(task.blocks) ? task.blocks : [];
        if (blocks.length === 0) {
            errors.push(`task ${tid}: needs at least one block`);
            continue;
        }
        const blockIds = new Set<string>();
        let hasImplementation = false;
        for (const block of blocks) {
            const bid = typeof block?.id === 'string' ? block.id : '';
            if (!bid || !ID_PATTERN.test(bid)) {
                errors.push(`task ${tid}: block id "${bid}" is invalid`);
                continue;
            }
            if (blockIds.has(bid)) errors.push(`task ${tid}: duplicate block id "${bid}"`);
            blockIds.add(bid);
            if (block.type !== 'implementation' && block.type !== 'review') {
                errors.push(`block ${tid}:${bid}: type must be "implementation" or "review"`);
            }
            if (block.type === 'implementation') hasImplementation = true;
            if (!block.title || typeof block.title !== 'string') errors.push(`block ${tid}:${bid}: title is required`);
            if (!block.instructions || typeof block.instructions !== 'string') {
                errors.push(`block ${tid}:${bid}: instructions are required (what the agent must do)`);
            }
            for (const dep of block.deps ?? []) {
                if (dep === bid) errors.push(`block ${tid}:${bid}: depends on itself`);
            }
        }
        // Deps must reference blocks in the same task
        for (const block of blocks) {
            for (const dep of block.deps ?? []) {
                if (!blockIds.has(dep)) {
                    errors.push(`block ${tid}:${block.id}: unknown dep "${dep}" (block deps reference block ids within the same task)`);
                }
            }
        }
        if (!hasImplementation) errors.push(`task ${tid}: needs at least one implementation block`);
        const blockCycle = detectCycle([...blockIds], id => (blocks.find(b => b.id === id)?.deps ?? []).filter(d => blockIds.has(d)));
        if (blockCycle) errors.push(`task ${tid}: block dependency cycle: ${blockCycle.join(' → ')}`);
    }

    for (const task of tasks) {
        for (const dep of task?.deps ?? []) {
            if (!taskIds.has(dep)) errors.push(`task ${task.id}: unknown dep "${dep}"`);
        }
    }
    const taskCycle = detectCycle([...taskIds], id => (tasks.find(t => t.id === id)?.deps ?? []).filter(d => taskIds.has(d)));
    if (taskCycle) errors.push(`task dependency cycle: ${taskCycle.join(' → ')}`);

    if (errors.length > 0) {
        throw new PlanWeaveError(`Invalid plan:\n- ${errors.join('\n- ')}`);
    }

    const now = new Date().toISOString();
    return {
        version: 'alma-plan/v1',
        title: m.title!,
        goal: m.goal!,
        createdAt: typeof m.createdAt === 'string' ? m.createdAt : now,
        updatedAt: now,
        tasks: tasks as PlanTask[],
    };
}

// ── Status derivation ───────────────────────────────────────────────

function blockRuntime(state: PlanState, ref: string): BlockRuntime {
    let rt = state.blocks[ref];
    if (!rt) {
        rt = { status: 'pending', runs: 0, cycles: 0 };
        state.blocks[ref] = rt;
    }
    return rt;
}

function taskStatus(manifest: PlanManifest, state: PlanState, task: PlanTask): TaskStatus {
    const runtimes = task.blocks.map(b => blockRuntime(state, makeRef(task.id, b.id)));
    if (runtimes.every(rt => rt.status === 'done')) return 'done';
    if (runtimes.some(rt => rt.status === 'in_progress' || rt.status === 'done' || rt.runs > 0 || rt.cycles > 0)) {
        return 'in_progress';
    }
    const depsDone = (task.deps ?? []).every(depId => {
        const dep = manifest.tasks.find(t => t.id === depId);
        return dep ? taskStatus(manifest, state, dep) === 'done' : false;
    });
    return depsDone ? 'ready' : 'pending';
}

/**
 * Re-derive pending/ready for every non-terminal block from the dependency
 * graph. Mirrors PlanWeave's ensureStateForManifest: completing a block
 * automatically unlocks its dependents.
 */
function deriveStatuses(manifest: PlanManifest, state: PlanState): void {
    for (const task of manifest.tasks) {
        const taskDepsDone = (task.deps ?? []).every(depId => {
            const dep = manifest.tasks.find(t => t.id === depId);
            return dep ? dep.blocks.every(b => blockRuntime(state, makeRef(dep.id, b.id)).status === 'done') : false;
        });
        for (const block of task.blocks) {
            const ref = makeRef(task.id, block.id);
            const rt = blockRuntime(state, ref);
            if (rt.status === 'done' || rt.status === 'in_progress' || rt.status === 'blocked') continue;
            const blockDepsDone = (block.deps ?? []).every(depId => blockRuntime(state, makeRef(task.id, depId)).status === 'done');
            rt.status = taskDepsDone && blockDepsDone ? 'ready' : 'pending';
        }
    }
}

function openFeedback(state: PlanState): PlanFeedback | null {
    return state.feedback.find(fb => fb.status === 'open') ?? null;
}

// ── Snapshot ────────────────────────────────────────────────────────

export function getSnapshot(rootDir: string): PlanSnapshot {
    const manifest = loadManifest(rootDir);
    if (!manifest) {
        return {
            exists: false,
            workspacePath: rootDir,
            tasks: [],
            current: null,
            openFeedback: null,
            progress: { done: 0, total: 0 },
        };
    }
    const state = loadState(rootDir);
    deriveStatuses(manifest, state);

    let done = 0;
    let total = 0;
    const tasks: PlanSnapshotTask[] = manifest.tasks.map(task => {
        const blocks: PlanSnapshotBlock[] = task.blocks.map(block => {
            const ref = makeRef(task.id, block.id);
            const rt = blockRuntime(state, ref);
            total++;
            if (rt.status === 'done') done++;
            return {
                ref,
                id: block.id,
                type: block.type,
                title: block.title,
                status: rt.status,
                runs: rt.runs,
                cycles: rt.cycles,
                maxReviewCycles: block.type === 'review' ? (block.maxReviewCycles ?? DEFAULT_MAX_REVIEW_CYCLES) : undefined,
                outcome: rt.outcome,
                blockedReason: rt.blockedReason,
            };
        });
        return {
            id: task.id,
            title: task.title,
            status: taskStatus(manifest, state, task),
            deps: task.deps ?? [],
            blocks,
        };
    });

    return {
        exists: true,
        workspacePath: rootDir,
        ownerThreadId: manifest.ownerThreadId,
        title: manifest.title,
        goal: manifest.goal,
        tasks,
        current: state.current,
        openFeedback: openFeedback(state),
        progress: { done, total },
        createdAt: manifest.createdAt,
        updatedAt: state.updatedAt,
    };
}

// ── Plan lifecycle ──────────────────────────────────────────────────

const DEFAULT_MAX_REVIEW_CYCLES = 3;

export function setPlan(rootDir: string, input: unknown, options?: { force?: boolean; ownerThreadId?: string }): PlanSnapshot {
    const manifest = validateManifest(input);
    const existing = loadManifest(rootDir);
    if (existing && !options?.force) {
        const snapshot = getSnapshot(rootDir);
        const started = snapshot.tasks.some(t => t.status === 'in_progress' || t.status === 'done');
        const finished = snapshot.progress.total > 0 && snapshot.progress.done === snapshot.progress.total;
        if (started && !finished) {
            throw new PlanWeaveError(
                `A plan ("${existing.title}") is already in progress in ${rootDir}. ` +
                    'Finish it, or pass --force to replace it (previous plan is archived automatically).',
                409
            );
        }
    }
    if (existing) archivePlan(rootDir);
    // The owner comes from Alma's authenticated thread context, never from the
    // user-authored manifest. This keeps a workspace plan visually scoped to
    // the conversation that started it.
    manifest.ownerThreadId = options?.ownerThreadId?.trim() || undefined;
    manifest.createdAt = new Date().toISOString();
    writeJson(manifestPath(rootDir), manifest);
    const state: PlanState = { blocks: {}, current: null, feedback: [], updatedAt: manifest.createdAt };
    deriveStatuses(manifest, state);
    saveState(rootDir, state);
    notifyChange(rootDir);
    return getSnapshot(rootDir);
}

/**
 * Return the plan only to its originating thread. Legacy plans deliberately
 * remain hidden until their next mutation claims an owner; showing them in
 * every sibling thread is the bug this boundary prevents.
 */
export function getSnapshotForThread(rootDir: string, threadId: string): PlanSnapshot {
    const snapshot = getSnapshot(rootDir);
    if (!snapshot.exists || snapshot.ownerThreadId === threadId) return snapshot;
    return {
        exists: false,
        workspacePath: rootDir,
        tasks: [],
        current: null,
        openFeedback: null,
        progress: { done: 0, total: 0 },
    };
}

/** Claim a legacy unowned plan on its next thread-bound mutation. */
export function claimPlanOwnership(rootDir: string, threadId?: string): void {
    const ownerThreadId = threadId?.trim();
    if (!ownerThreadId) return;
    const manifest = loadManifest(rootDir);
    if (!manifest) return;
    if (manifest.ownerThreadId && manifest.ownerThreadId !== ownerThreadId) {
        throw new PlanWeaveError('This plan belongs to another thread.', 409);
    }
    if (!manifest.ownerThreadId) {
        manifest.ownerThreadId = ownerThreadId;
        writeJson(manifestPath(rootDir), manifest);
    }
}

export function resetPlan(rootDir: string): PlanSnapshot {
    const manifest = loadManifest(rootDir);
    if (!manifest) throw new PlanWeaveError(`No plan found in ${rootDir}`, 404);
    fs.rmSync(resultsDir(rootDir), { recursive: true, force: true });
    const state: PlanState = { blocks: {}, current: null, feedback: [], updatedAt: new Date().toISOString() };
    deriveStatuses(manifest, state);
    saveState(rootDir, state);
    notifyChange(rootDir);
    return getSnapshot(rootDir);
}

export function archivePlan(rootDir: string): { archivedTo: string | null } {
    const manifest = loadManifest(rootDir);
    if (!manifest) return { archivedTo: null };
    const slug =
        manifest.title
            .toLowerCase()
            .replace(/[^a-z0-9]+/g, '-')
            .replace(/^-+|-+$/g, '')
            .slice(0, 40) || 'plan';
    const stamp = new Date().toISOString().replace(/[:.]/g, '-');
    const dest = path.join(rootDir, '.alma', 'plan-archive', `${stamp}-${slug}`);
    fs.mkdirSync(path.dirname(dest), { recursive: true });
    fs.renameSync(planDir(rootDir), dest);
    notifyChange(rootDir);
    return { archivedTo: dest };
}

export function deletePlan(rootDir: string): void {
    fs.rmSync(planDir(rootDir), { recursive: true, force: true });
    notifyChange(rootDir);
}

// ── Claiming ────────────────────────────────────────────────────────

function requireManifest(rootDir: string): PlanManifest {
    const manifest = loadManifest(rootDir);
    if (!manifest) {
        throw new PlanWeaveError(`No plan found in ${rootDir}. Create one with: alma plan set --file <plan.json>`, 404);
    }
    return manifest;
}

export function claimNext(rootDir: string): ClaimResult {
    const manifest = requireManifest(rootDir);
    const state = loadState(rootDir);
    deriveStatuses(manifest, state);

    // 1. Open feedback outranks everything: rework must land before new work.
    const fb = openFeedback(state);
    if (fb) {
        const alreadyClaimed = state.current?.kind === 'feedback' && state.current.id === fb.id;
        if (!alreadyClaimed) {
            state.current = { kind: 'feedback', id: fb.id, claimedAt: new Date().toISOString() };
            saveState(rootDir, state);
            notifyChange(rootDir);
        }
        const { task } = findBlock(manifest, fb.sourceRef);
        return {
            kind: 'feedback',
            feedbackId: fb.id,
            agent: task.agent,
            packet: renderFeedbackPacket(manifest, fb),
            alreadyClaimed,
        };
    }

    // 2. Resume the current claim if one exists (idempotent claim).
    if (state.current?.kind === 'block') {
        const ref = state.current.id;
        const { task, block } = findBlock(manifest, ref);
        return {
            kind: 'block',
            ref,
            blockType: block.type,
            agent: block.agent ?? task.agent,
            packet: renderBlockPacket(rootDir, manifest, state, task, block),
            alreadyClaimed: true,
        };
    }

    // 3. First ready block in manifest order.
    for (const task of manifest.tasks) {
        for (const block of task.blocks) {
            const ref = makeRef(task.id, block.id);
            const rt = blockRuntime(state, ref);
            if (rt.status !== 'ready') continue;
            rt.status = 'in_progress';
            state.current = { kind: 'block', id: ref, claimedAt: new Date().toISOString() };
            saveState(rootDir, state);
            notifyChange(rootDir);
            return {
                kind: 'block',
                ref,
                blockType: block.type,
                agent: block.agent ?? task.agent,
                packet: renderBlockPacket(rootDir, manifest, state, task, block),
                alreadyClaimed: false,
            };
        }
    }

    // 4. Nothing claimable — explain why.
    const snapshot = getSnapshot(rootDir);
    if (snapshot.progress.done === snapshot.progress.total) {
        return { kind: 'none', reason: 'All blocks are done — the plan is complete. 🎉' };
    }
    const blocked = snapshot.tasks.flatMap(t => t.blocks.filter(b => b.status === 'blocked'));
    if (blocked.length > 0) {
        return {
            kind: 'none',
            reason:
                `No claimable work. Blocked blocks: ${blocked.map(b => `${b.ref} (${b.blockedReason ?? 'no reason'})`).join(', ')}. ` +
                'Unblock with: alma plan unblock <ref>',
        };
    }
    return { kind: 'none', reason: 'No claimable work — remaining blocks are waiting on dependencies.' };
}

// ── Submissions ─────────────────────────────────────────────────────

function ensureClaimable(state: PlanState, ref: string, rt: BlockRuntime): void {
    if (state.current?.kind === 'block' && state.current.id === ref) return;
    if (state.current) {
        throw new PlanWeaveError(`Another work item is in progress (${state.current.kind} ${state.current.id}). ` + 'Finish it first, or run: alma plan claim');
    }
    if (rt.status !== 'ready' && rt.status !== 'in_progress') {
        throw new PlanWeaveError(`Block ${ref} is ${rt.status} — it cannot accept a submission yet.`);
    }
}

function writeResult(rootDir: string, taskId: string, fileName: string, content: string): string {
    const dir = path.join(resultsDir(rootDir), taskId);
    fs.mkdirSync(dir, { recursive: true });
    const filePath = path.join(dir, fileName);
    fs.writeFileSync(filePath, content.endsWith('\n') ? content : content + '\n', 'utf-8');
    return filePath;
}

export interface SubmitResultOutput {
    ref: string;
    runId: number;
    status: BlockStatus;
    reportPath: string;
    next: string;
}

export function submitResult(rootDir: string, ref: string, report: string): SubmitResultOutput {
    if (!report || !report.trim()) throw new PlanWeaveError('Report content is required.');
    const manifest = requireManifest(rootDir);
    const state = loadState(rootDir);
    deriveStatuses(manifest, state);
    const { task, block } = findBlock(manifest, ref);
    if (block.type !== 'implementation') {
        throw new PlanWeaveError(`Block ${ref} is a review block — use: alma plan review ${ref} --verdict <passed|needs_changes>`);
    }
    const rt = blockRuntime(state, ref);
    ensureClaimable(state, ref, rt);

    const runId = rt.runs + 1;
    const reportPath = writeResult(rootDir, task.id, `${block.id}.run-${runId}.md`, report);
    rt.runs = runId;
    rt.status = 'done';
    rt.updatedAt = new Date().toISOString();
    state.current = null;
    deriveStatuses(manifest, state);
    saveState(rootDir, state);
    notifyChange(rootDir);

    return { ref, runId, status: rt.status, reportPath, next: 'alma plan claim' };
}

export interface SubmitReviewOutput {
    ref: string;
    verdict: ReviewVerdict;
    cycles: number;
    status: BlockStatus;
    outcome?: BlockOutcome;
    feedbackId?: string;
    resultPath: string;
    next: string;
}

export function submitReview(rootDir: string, ref: string, verdict: ReviewVerdict, notes: string): SubmitReviewOutput {
    if (verdict !== 'passed' && verdict !== 'needs_changes') {
        throw new PlanWeaveError('Verdict must be "passed" or "needs_changes".');
    }
    if (verdict === 'needs_changes' && (!notes || !notes.trim())) {
        throw new PlanWeaveError('A needs_changes verdict requires notes describing the required changes.');
    }
    const manifest = requireManifest(rootDir);
    const state = loadState(rootDir);
    deriveStatuses(manifest, state);
    const { task, block } = findBlock(manifest, ref);
    if (block.type !== 'review') {
        throw new PlanWeaveError(`Block ${ref} is an implementation block — use: alma plan submit ${ref} --report <file>`);
    }
    const rt = blockRuntime(state, ref);
    ensureClaimable(state, ref, rt);

    const attempt = rt.cycles + 1;
    const resultPath = writeResult(
        rootDir,
        task.id,
        `${block.id}.review-${attempt}.md`,
        `# Review ${ref} — attempt ${attempt}\n\nVerdict: ${verdict}\n\n${notes || '(no notes)'}`
    );
    rt.updatedAt = new Date().toISOString();
    state.current = null;

    if (verdict === 'passed') {
        rt.status = 'done';
        rt.outcome = 'passed';
        deriveStatuses(manifest, state);
        saveState(rootDir, state);
        notifyChange(rootDir);
        return { ref, verdict, cycles: rt.cycles, status: rt.status, outcome: rt.outcome, resultPath, next: 'alma plan claim' };
    }

    rt.cycles = attempt;
    const maxCycles = block.maxReviewCycles ?? DEFAULT_MAX_REVIEW_CYCLES;
    if (rt.cycles >= maxCycles) {
        // Give up gracefully like PlanWeave's max_cycles_reached: complete the
        // gate so the plan can proceed, but record the outcome for the record.
        rt.status = 'done';
        rt.outcome = 'max_cycles';
        deriveStatuses(manifest, state);
        saveState(rootDir, state);
        notifyChange(rootDir);
        return {
            ref,
            verdict,
            cycles: rt.cycles,
            status: rt.status,
            outcome: rt.outcome,
            resultPath,
            next: 'alma plan claim  # review cycle limit reached; gate closed as max_cycles',
        };
    }

    const feedbackId = `FB-${state.feedback.length + 1}`;
    state.feedback.push({
        id: feedbackId,
        sourceRef: ref,
        content: notes,
        status: 'open',
        createdAt: new Date().toISOString(),
    });
    writeResult(rootDir, task.id, `${feedbackId}.md`, `# ${feedbackId} — feedback from ${ref}\n\n${notes}`);
    rt.status = 'ready'; // re-review happens after the feedback is resolved
    saveState(rootDir, state);
    notifyChange(rootDir);
    return {
        ref,
        verdict,
        cycles: rt.cycles,
        status: rt.status,
        feedbackId,
        resultPath,
        next: 'alma plan claim  # next claim returns the feedback rework item',
    };
}

export interface ResolveFeedbackOutput {
    feedbackId: string;
    reviewRef: string;
    reportPath: string;
    next: string;
}

export function resolveFeedback(rootDir: string, report: string): ResolveFeedbackOutput {
    if (!report || !report.trim()) throw new PlanWeaveError('A rework report is required.');
    const manifest = requireManifest(rootDir);
    const state = loadState(rootDir);
    const fb = openFeedback(state);
    if (!fb) throw new PlanWeaveError('No open feedback to resolve.', 404);
    const { task } = findBlock(manifest, fb.sourceRef);

    const reportPath = writeResult(rootDir, task.id, `${fb.id}.resolution.md`, report);
    fb.status = 'resolved';
    fb.resolvedAt = new Date().toISOString();
    if (state.current?.kind === 'feedback' && state.current.id === fb.id) {
        state.current = null;
    }
    deriveStatuses(manifest, state);
    saveState(rootDir, state);
    notifyChange(rootDir);
    return {
        feedbackId: fb.id,
        reviewRef: fb.sourceRef,
        reportPath,
        next: 'alma plan claim  # the review block is ready for re-review',
    };
}

export function setBlocked(rootDir: string, ref: string, blocked: boolean, reason?: string): PlanSnapshot {
    const manifest = requireManifest(rootDir);
    const state = loadState(rootDir);
    findBlock(manifest, ref); // validates ref
    const rt = blockRuntime(state, ref);
    if (blocked) {
        if (rt.status === 'done') throw new PlanWeaveError(`Block ${ref} is already done.`);
        if (!reason || !reason.trim()) throw new PlanWeaveError('A reason is required to block a block.');
        rt.status = 'blocked';
        rt.blockedReason = reason;
        if (state.current?.kind === 'block' && state.current.id === ref) state.current = null;
    } else {
        if (rt.status !== 'blocked') throw new PlanWeaveError(`Block ${ref} is not blocked.`);
        rt.status = 'pending';
        rt.blockedReason = undefined;
    }
    rt.updatedAt = new Date().toISOString();
    deriveStatuses(manifest, state);
    saveState(rootDir, state);
    notifyChange(rootDir);
    return getSnapshot(rootDir);
}

// ── Work packet rendering ───────────────────────────────────────────

function latestRunReports(rootDir: string, taskId: string, blockIds: string[], state: PlanState, maxChars = 1600): string[] {
    const sections: string[] = [];
    for (const blockId of blockIds) {
        const rt = state.blocks[makeRef(taskId, blockId)];
        if (!rt || rt.runs === 0) continue;
        const filePath = path.join(resultsDir(rootDir), taskId, `${blockId}.run-${rt.runs}.md`);
        try {
            let content = fs.readFileSync(filePath, 'utf-8').trim();
            if (content.length > maxChars) content = content.slice(0, maxChars) + '\n…(truncated — read the full report at the path below)';
            sections.push(`### ${taskId}:${blockId} (run ${rt.runs})\n\n${content}\n\n_Full report: ${filePath}_`);
        } catch {
            // report file missing — skip
        }
    }
    return sections;
}

function renderBlockPacket(rootDir: string, manifest: PlanManifest, state: PlanState, task: PlanTask, block: PlanBlock): string {
    const ref = makeRef(task.id, block.id);
    const rt = blockRuntime(state, ref);
    const lines: string[] = [];
    lines.push(`# Work packet — ${ref}: ${block.title}`);
    lines.push('');
    lines.push(`**Plan:** ${manifest.title}`);
    lines.push(`**Goal:** ${manifest.goal}`);
    lines.push('');
    lines.push(`## Task ${task.id}: ${task.title}`);
    if (task.description) lines.push('', task.description);
    if (task.acceptance && task.acceptance.length > 0) {
        lines.push('', '### Acceptance criteria', '', ...task.acceptance.map(a => `- ${a}`));
    }
    const deps = block.deps ?? [];
    if (deps.length > 0) {
        lines.push('', '### Upstream blocks (all done)');
        lines.push(
            '',
            ...deps.map(d => {
                const depBlock = task.blocks.find(b => b.id === d);
                return `- ${task.id}:${d} — ${depBlock?.title ?? ''}`;
            })
        );
    }
    lines.push('', `## Your ${block.type} block`, '', block.instructions.trim());

    if (block.type === 'review') {
        const implIds = deps.length > 0 ? deps : task.blocks.filter(b => b.type === 'implementation').map(b => b.id);
        const reports = latestRunReports(rootDir, task.id, implIds, state);
        if (reports.length > 0) {
            lines.push('', '## Implementation reports under review', '', reports.join('\n\n'));
        }
        const maxCycles = block.maxReviewCycles ?? DEFAULT_MAX_REVIEW_CYCLES;
        lines.push(
            '',
            '## How to conclude',
            '',
            `This is review attempt ${rt.cycles + 1} of ${maxCycles}.`,
            'Judge the work against the acceptance criteria. Do NOT fix anything yourself.',
            '',
            '- Pass:',
            `  \`alma plan review ${ref} --verdict passed --notes "<evidence>"\``,
            '- Request changes (be concrete and scoped):',
            `  \`alma plan review ${ref} --verdict needs_changes --notes "<required changes>"\``
        );
    } else {
        lines.push(
            '',
            '## How to conclude',
            '',
            'When the work is done and verified, write a short report (summary, changed files,',
            'verification performed, remaining risks) and submit it:',
            '',
            `  \`alma plan submit ${ref} --report <report.md>\`  (or pipe: \`... | alma plan submit ${ref} --report -\`)`
        );
    }
    return lines.join('\n');
}

function renderFeedbackPacket(manifest: PlanManifest, fb: PlanFeedback): string {
    const { taskId } = parseRef(fb.sourceRef);
    const task = manifest.tasks.find(t => t.id === taskId);
    const lines: string[] = [];
    lines.push(`# Work packet — ${fb.id}: rework requested by ${fb.sourceRef}`);
    lines.push('');
    lines.push(`**Plan:** ${manifest.title}`);
    lines.push(`**Goal:** ${manifest.goal}`);
    if (task) {
        lines.push('', `## Task ${task.id}: ${task.title}`);
        if (task.acceptance && task.acceptance.length > 0) {
            lines.push('', '### Acceptance criteria', '', ...task.acceptance.map(a => `- ${a}`));
        }
    }
    lines.push(
        '',
        '## Review feedback to address',
        '',
        fb.content.trim(),
        '',
        '## How to conclude',
        '',
        'Address every item above with the smallest scoped change, verify, then submit a rework report:',
        '',
        '  `alma plan resolve --report <report.md>`  (or pipe: `... | alma plan resolve --report -`)',
        '',
        'After that, the review block is automatically re-opened for re-review.'
    );
    return lines.join('\n');
}

// ── Block detail (alma plan show) ───────────────────────────────────

export interface BlockDetail {
    ref: string;
    type: PlanBlockType;
    title: string;
    instructions: string;
    status: BlockStatus;
    runs: number;
    cycles: number;
    outcome?: BlockOutcome;
    blockedReason?: string;
    deps: string[];
    task: { id: string; title: string; acceptance: string[] };
    artifacts: string[];
}

export function getBlockDetail(rootDir: string, ref: string): BlockDetail {
    const manifest = requireManifest(rootDir);
    const state = loadState(rootDir);
    deriveStatuses(manifest, state);
    const { task, block } = findBlock(manifest, ref);
    const rt = blockRuntime(state, ref);
    const dir = path.join(resultsDir(rootDir), task.id);
    let artifacts: string[] = [];
    try {
        artifacts = fs
            .readdirSync(dir)
            .filter(f => f.startsWith(`${block.id}.`))
            .map(f => path.join(dir, f));
    } catch {
        // no results yet
    }
    return {
        ref,
        type: block.type,
        title: block.title,
        instructions: block.instructions,
        status: rt.status,
        runs: rt.runs,
        cycles: rt.cycles,
        outcome: rt.outcome,
        blockedReason: rt.blockedReason,
        deps: block.deps ?? [],
        task: { id: task.id, title: task.title, acceptance: task.acceptance ?? [] },
        artifacts,
    };
}
