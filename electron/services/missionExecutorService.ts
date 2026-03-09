/**
 * MissionExecutorService — Autonomous mission execution engine.
 *
 * Runs on a timer, detects stalled missions (active + pending goals + no running agents),
 * spawns coding agents to work on them, monitors progress, updates mission state.
 *
 * This is the CODE-LEVEL mechanism that makes Alma a proactive manager,
 * not just a chatbot that creates mission cards and forgets about them.
 */

import * as fs from 'fs';
import * as path from 'path';
import * as os from 'os';
import { createTask, listTasks, updateTaskResult, onTaskCompletion } from '../tools/taskManager';
import { executeAgentInBackground } from '../tools/agentExecutor';
import { getAIModelByProviderId } from '../ai-model';
import { databaseService } from '../database-sqlite';
import type { UIMessage } from 'ai';

// Thread notification callback — injected by server.ts with WebSocket broadcast support
type ThreadNotifier = (threadId: string, message: UIMessage) => void;
let threadNotifier: ThreadNotifier | null = null;

export function setThreadNotifier(notifier: ThreadNotifier): void {
    threadNotifier = notifier;
}

// Chat takeover callback — injected by server.ts to let Alma's own AI handle failed goals
type ChatTakeoverCallback = (opts: { missionId: string; goalId: number; prompt: string; missionDescription: string }) => Promise<{ threadId: string } | null>;
let chatTakeoverCallback: ChatTakeoverCallback | null = null;

export function setChatTakeoverCallback(cb: ChatTakeoverCallback): void {
    chatTakeoverCallback = cb;
}

// Track active chat takeovers: threadId → { missionId, goalId }
const chatTakeovers = new Map<string, { missionId: string; goalId: number }>();

/**
 * Called by server.ts when a generation completes on a takeover thread.
 * Updates mission goal status based on the AI's response.
 */
export function onChatTakeoverComplete(threadId: string, success: boolean, summary?: string): void {
    const takeover = chatTakeovers.get(threadId);
    if (!takeover) return;
    chatTakeovers.delete(threadId);

    const missions = readMissions();
    const mission = missions.find(m => m.id === takeover.missionId);
    if (!mission) return;

    const goal = mission.goals.find(g => g.id === takeover.goalId);
    if (!goal) return;

    if (success) {
        goal.status = 'done';
        goal.note = `Completed by Alma chat takeover: ${(summary || 'Done').substring(0, 150)}`;
        logMission(mission, `Goal #${goal.id} completed via Alma chat takeover (thread ${threadId.substring(0, 8)})`, 'goal-done');
        console.log(`[MissionExecutor] ✅ Goal #${goal.id} of ${mission.id} completed via chat takeover`);

        const done = mission.goals.filter(g => g.status === 'done').length;
        notifyThread(
            mission.threadId,
            `📋 **Mission Progress** — ${mission.description}\n\n✅ Goal #${goal.id} completed (Alma takeover): ${goal.text}\n📊 Progress: ${done}/${mission.goals.length} goals done`,
            mission.id
        );
    } else {
        goal.status = 'blocked';
        goal.note = `Failed even with Alma chat takeover: ${(summary || 'Unknown error').substring(0, 150)}`;
        logMission(mission, `Goal #${goal.id} failed via Alma chat takeover — blocked`, 'goal-blocked');
        console.log(`[MissionExecutor] 🔴 Goal #${goal.id} of ${mission.id} failed chat takeover — blocked`);

        notifyThread(
            mission.threadId,
            `⚠️ **Mission Update** — ${mission.description}\n\n🔴 Goal #${goal.id} could not be completed even by Alma: ${goal.text}`,
            mission.id
        );
    }

    // Check if all goals are done → auto-complete mission
    const allDone = mission.goals.every(g => g.status === 'done');
    if (allDone && mission.goals.length > 0) {
        mission.status = 'completed';
        mission.completedAt = new Date().toISOString();
        mission.summary = `All ${mission.goals.length} goals completed`;
        logMission(mission, 'Mission auto-completed — all goals done', 'mission-complete');
        notifyThread(
            mission.threadId,
            `🎉 **Mission Complete!** — ${mission.description}\n\nAll ${mission.goals.length} goals completed.\n${mission.goals.map(g => `✅ ${g.text}`).join('\n')}`,
            mission.id
        );
    }

    writeMissions(missions);
    triggerMissionCheck();
}

/**
 * Inject a mission progress message into the originating chat thread.
 * Uses the injected notifier which handles both DB write and WebSocket broadcast.
 */
function notifyThread(threadId: string | undefined, text: string, missionId?: string): void {
    if (!threadId || !threadNotifier) return;
    try {
        // Include mission marker so the chat UI renders an interactive card
        const markedText = missionId ? `<!-- mission:${missionId} -->\n${text}` : text;
        const uiMessage: UIMessage = {
            id: `mission-${Date.now()}-${Math.random().toString(36).slice(2, 8)}`,
            role: 'assistant',
            parts: [
                {
                    type: 'text',
                    text: markedText,
                },
            ],
            createdAt: new Date(),
        };
        threadNotifier(threadId, uiMessage);
        console.log(`[MissionExecutor] 💬 Notified thread ${threadId.substring(0, 8)}: ${text.substring(0, 60)}...`);
    } catch (err) {
        console.error('[MissionExecutor] Failed to notify thread:', err);
    }
}

// Types
interface MissionGoal {
    id: number;
    text: string;
    status: 'pending' | 'in-progress' | 'done' | 'blocked';
    note?: string;
}

interface MissionAgent {
    taskId: string;
    role: string;
    assignedAt: string;
    goalId?: number;
}

interface Mission {
    id: string;
    description: string;
    status: 'pending' | 'active' | 'completed' | 'cancelled';
    goals: MissionGoal[];
    agents: MissionAgent[];
    logs: Array<{ text: string; at: string; type?: string; agent?: string }>;
    threadId?: string;
    createdAt: string;
    updatedAt: string;
    completedAt: string | null;
    summary: string | null;
}

// Config
const CHECK_INTERVAL_MS = 2 * 60 * 1000; // 2 minutes for active missions
const MAX_CONCURRENT_AGENTS_PER_MISSION = 1; // One agent at a time per mission
const MAX_GLOBAL_CONCURRENT_AGENTS = 2; // Max agents across ALL missions (budget protection)
const STUCK_AGENT_THRESHOLD_MS = 15 * 60 * 1000; // 15 minutes before considering agent stuck
const MAX_RETRIES_PER_GOAL = 1;

// State
const goalRetries = new Map<string, number>(); // "missionId:goalId" → retry count

async function resolveModelString(modelStr: string) {
    let providerId: string;
    let modelId: string;

    if (modelStr.includes(':')) {
        // Format: providerId:modelId (may have multiple colons for plugin providers)
        const colonIdx = modelStr.indexOf(':');
        providerId = modelStr.substring(0, colonIdx);
        modelId = modelStr.substring(colonIdx + 1);
    } else {
        // Format: just modelId — need to find matching provider
        modelId = modelStr;
        const sqlite = databaseService.getSqlite();
        if (!sqlite) return null;
        const row = sqlite
            .prepare(
                `SELECT id FROM providers
                 WHERE enabled = 1 AND api_key != '' AND api_key != 'dummy'
                 AND (models LIKE ? OR available_models LIKE ?)
                 LIMIT 1`
            )
            .get(`%${modelId}%`, `%${modelId}%`) as { id: string } | undefined;
        if (!row) {
            console.error(`[MissionExecutor] No provider found for model: ${modelId}`);
            return null;
        }
        providerId = row.id;
    }

    console.log(`[MissionExecutor] Resolving model: provider=${providerId}, model=${modelId}`);
    return await getAIModelByProviderId(providerId, modelId);
}

async function getDefaultModel() {
    try {
        const settingsRow = databaseService.getSettings();
        if (!settingsRow) return null;
        const settings = JSON.parse(settingsRow.settingsData);
        const defaultModelStr: string | undefined = settings?.chat?.defaultModel;

        // If defaultModel is explicitly set, use it
        if (defaultModelStr) {
            return await resolveModelString(defaultModelStr);
        }

        // Fallback: pick the most recently used model from modelUsageHistory
        const usageHistory: Record<string, number> | undefined = settings?.chat?.modelUsageHistory;
        if (usageHistory && Object.keys(usageHistory).length > 0) {
            // Sort by timestamp descending (most recent first)
            const sorted = Object.entries(usageHistory).sort((a, b) => b[1] - a[1]);
            for (const [modelKey] of sorted) {
                console.log(`[MissionExecutor] Trying most recently used model: ${modelKey}`);
                const model = await resolveModelString(modelKey);
                if (model) return model;
            }
        }

        console.error('[MissionExecutor] No default model and no usable model in usage history');
        return null;
    } catch (err) {
        console.error('[MissionExecutor] Failed to get default model:', err);
        return null;
    }
}

function getMissionsPath(): string {
    return path.join(os.homedir(), '.config', 'alma', 'missions', 'missions.json');
}

function readMissions(): Mission[] {
    try {
        const p = getMissionsPath();
        if (!fs.existsSync(p)) return [];
        return JSON.parse(fs.readFileSync(p, 'utf-8'));
    } catch {
        return [];
    }
}

function writeMissions(missions: Mission[]): void {
    try {
        const p = getMissionsPath();
        const dir = path.dirname(p);
        if (!fs.existsSync(dir)) fs.mkdirSync(dir, { recursive: true });
        fs.writeFileSync(p, JSON.stringify(missions, null, 2), 'utf-8');
    } catch (err) {
        console.error('[MissionExecutor] Failed to write missions:', err);
    }
}

function logMission(mission: Mission, text: string, type?: string, agent?: string): void {
    mission.logs.push({
        text,
        at: new Date().toISOString(),
        ...(type ? { type } : {}),
        ...(agent ? { agent } : {}),
    });
    mission.updatedAt = new Date().toISOString();
}

function getNextPendingGoal(mission: Mission): MissionGoal | undefined {
    return mission.goals.find(g => {
        if (g.status !== 'pending') return false;

        // Count how many agents have already attempted this goal
        const attempts = mission.agents.filter(a => String(a.goalId) === String(g.id)).length;
        if (attempts > MAX_RETRIES_PER_GOAL + 1) {
            // Too many attempts — block this goal
            g.status = 'blocked';
            g.note = `Blocked after ${attempts} failed attempts`;
            console.log(`[MissionExecutor] 🚫 Goal #${g.id} blocked after ${attempts} attempts`);
            return false;
        }
        return true;
    });
}

function getRunningAgentCount(mission: Mission): number {
    const allTasks = listTasks();
    return mission.agents.filter(a => {
        const task = allTasks.find(t => t.id === a.taskId);
        return task && (task.status === 'running' || task.status === 'created');
    }).length;
}

function buildPromptForGoal(mission: Mission, goal: MissionGoal): string {
    const completedGoals = mission.goals
        .filter(g => g.status === 'done')
        .map(g => `  ✅ ${g.text}${g.note ? ` (${g.note})` : ''}`)
        .join('\n');

    const pendingGoals = mission.goals
        .filter(g => g.status === 'pending' && g.id !== goal.id)
        .map(g => `  ⬜ ${g.text}`)
        .join('\n');

    return `You are working on a mission: "${mission.description}"

Mission ID: ${mission.id}

${completedGoals ? `Already completed:\n${completedGoals}\n` : ''}
YOUR CURRENT TASK (Goal #${goal.id}):
  → ${goal.text}

${pendingGoals ? `Upcoming goals (not your responsibility yet):\n${pendingGoals}\n` : ''}
Instructions:
- Focus ONLY on completing Goal #${goal.id}
- When done, output a clear summary of what you accomplished
- If you encounter a blocker, explain what's blocking you
- Work in the project directory that makes sense for this task
- Be thorough but efficient`;
}

function checkAndUpdateCompletedAgents(missions: Mission[]): boolean {
    let changed = false;
    const allTasks = listTasks();

    for (const mission of missions) {
        if (mission.status !== 'active') continue;

        for (const agent of mission.agents) {
            const task = allTasks.find(t => t.id === agent.taskId);
            if (!task) continue;

            if (task.status === 'completed' && task.result) {
                const goalId = agent.goalId;
                if (goalId !== undefined) {
                    const goal = mission.goals.find(g => g.id === goalId);
                    if (goal && goal.status === 'in-progress') {
                        if (task.result.success) {
                            goal.status = 'done';
                            goal.note = (task.result.result || 'Completed by agent').substring(0, 200);
                            logMission(mission, `Goal #${goalId} completed by agent ${task.id.substring(0, 8)}`, 'goal-done', task.id);
                            console.log(`[MissionExecutor] ✅ Goal #${goalId} of ${mission.id} completed`);
                            const done = mission.goals.filter(g => g.status === 'done').length;
                            notifyThread(
                                mission.threadId,
                                `📋 **Mission Progress** — ${mission.description}\n\n✅ Goal #${goalId} completed: ${goal.text}\n📊 Progress: ${done}/${mission.goals.length} goals done`,
                                mission.id
                            );
                        } else {
                            const retryKey = `${mission.id}:${goalId}`;
                            const retries = goalRetries.get(retryKey) || 0;
                            if (retries < MAX_RETRIES_PER_GOAL) {
                                // Retry
                                goal.status = 'pending';
                                goal.note = `Retry ${retries + 1}: ${(task.result.error || 'Failed').substring(0, 100)}`;
                                goalRetries.set(retryKey, retries + 1);
                                logMission(
                                    mission,
                                    `Goal #${goalId} failed, will retry (${retries + 1}/${MAX_RETRIES_PER_GOAL}): ${task.result.error?.substring(0, 100)}`,
                                    'goal-retry',
                                    task.id
                                );
                                console.log(`[MissionExecutor] 🔄 Goal #${goalId} of ${mission.id} failed, retrying`);
                            } else if (chatTakeoverCallback && !goal.note?.includes('[chat-takeover]')) {
                                // Agent retries exhausted — attempt Alma chat takeover
                                goal.status = 'in-progress';
                                goal.note = `[chat-takeover] Alma taking over after ${retries + 1} agent failures`;
                                logMission(mission, `Goal #${goalId} — agent retries exhausted, attempting Alma chat takeover`, 'chat-takeover', task.id);
                                console.log(`[MissionExecutor] 🧠 Goal #${goalId} of ${mission.id} — Alma chat takeover`);
                                notifyThread(
                                    mission.threadId,
                                    `🧠 **Alma Takeover** — ${mission.description}\n\nAgent failed ${retries + 1} times on Goal #${goalId}. Alma is now handling it directly.\n→ ${goal.text}`,
                                    mission.id
                                );
                                // Fire and forget — completion handled by onChatTakeoverComplete
                                const prompt = buildPromptForGoal(mission, goal);
                                chatTakeoverCallback({
                                    missionId: mission.id,
                                    goalId: goal.id,
                                    prompt,
                                    missionDescription: mission.description,
                                })
                                    .then(result => {
                                        if (result) {
                                            chatTakeovers.set(result.threadId, { missionId: mission.id, goalId: goal.id });
                                            console.log(`[MissionExecutor] 🧠 Chat takeover thread ${result.threadId.substring(0, 8)} for goal #${goal.id}`);
                                        } else {
                                            // Takeover failed to start — fall back to blocked
                                            const ms = readMissions();
                                            const m = ms.find(x => x.id === mission.id);
                                            const g = m?.goals.find(x => x.id === goal.id);
                                            if (g) {
                                                g.status = 'blocked';
                                                g.note = `Chat takeover failed to start after ${retries + 1} agent failures`;
                                                logMission(m!, `Goal #${goalId} blocked — chat takeover failed to start`, 'goal-blocked');
                                                writeMissions(ms);
                                            }
                                        }
                                    })
                                    .catch(err => {
                                        console.error(`[MissionExecutor] Chat takeover error for goal #${goalId}:`, err);
                                        const ms = readMissions();
                                        const m = ms.find(x => x.id === mission.id);
                                        const g = m?.goals.find(x => x.id === goal.id);
                                        if (g) {
                                            g.status = 'blocked';
                                            g.note = `Chat takeover error: ${String(err).substring(0, 100)}`;
                                            logMission(m!, `Goal #${goalId} blocked — chat takeover error`, 'goal-blocked');
                                            writeMissions(ms);
                                        }
                                    });
                            } else {
                                goal.status = 'blocked';
                                goal.note = `Failed after ${retries + 1} attempts: ${(task.result.error || 'Unknown error').substring(0, 100)}`;
                                logMission(mission, `Goal #${goalId} blocked after ${retries + 1} failures`, 'goal-blocked', task.id);
                                console.log(`[MissionExecutor] 🔴 Goal #${goalId} of ${mission.id} blocked`);
                                notifyThread(
                                    mission.threadId,
                                    `⚠️ **Mission Update** — ${mission.description}\n\n🔴 Goal #${goalId} blocked after ${retries + 1} attempts: ${goal.text}\nError: ${(task.result.error || 'Unknown').substring(0, 200)}`,
                                    mission.id
                                );
                            }
                        }
                        changed = true;
                    }
                }
            }
        }

        // Auto-complete mission if all goals done
        const allDone = mission.goals.every(g => g.status === 'done');
        if (allDone && mission.goals.length > 0) {
            mission.status = 'completed';
            mission.completedAt = new Date().toISOString();
            mission.summary = `All ${mission.goals.length} goals completed automatically`;
            logMission(mission, 'Mission auto-completed — all goals done', 'mission-complete');
            console.log(`[MissionExecutor] 🎉 Mission ${mission.id} auto-completed`);
            notifyThread(
                mission.threadId,
                `🎉 **Mission Complete!** — ${mission.description}\n\nAll ${mission.goals.length} goals completed successfully.\n${mission.goals.map(g => `✅ ${g.text}`).join('\n')}`,
                mission.id
            );
            changed = true;
        }

        // Check if all remaining goals are blocked
        const allBlockedOrDone = mission.goals.every(g => g.status === 'done' || g.status === 'blocked');
        if (allBlockedOrDone && mission.goals.some(g => g.status === 'blocked')) {
            logMission(mission, 'All remaining goals are blocked — needs manual intervention', 'mission-stalled');
            console.log(`[MissionExecutor] ⚠️ Mission ${mission.id} stalled — all goals done or blocked`);
        }
    }

    return changed;
}

async function spawnAgentForGoal(mission: Mission, goal: MissionGoal): Promise<boolean> {
    const prompt = buildPromptForGoal(mission, goal);
    const task = createTask(`[${mission.id}] Goal #${goal.id}: ${goal.text.substring(0, 80)}`, prompt, 'coder');

    // Determine which coding agent will be used
    const acpxPath = await import('../tools/agentExecutor').then(m => m.getAcpxPath?.() ?? null).catch(() => null);
    const claudePath = await import('../tools/agentExecutor').then(m => m.getClaudeCodePath?.() ?? null).catch(() => null);
    const agentName = acpxPath ? 'Claude Code (acpx)' : claudePath ? 'Claude Code' : 'built-in';

    // Associate agent with mission
    mission.agents.push({
        taskId: task.id,
        role: agentName,
        assignedAt: new Date().toISOString(),
        goalId: goal.id,
    });

    // Mark goal as in-progress
    goal.status = 'in-progress';
    logMission(mission, `Spawned agent ${task.id.substring(0, 8)} for Goal #${goal.id}: ${goal.text.substring(0, 80)}`, 'agent-spawn', task.id);

    // Get default model and execute agent
    const model = await getDefaultModel();
    if (!model) {
        goal.status = 'pending';
        mission.agents.pop(); // Remove the agent entry we just added
        logMission(mission, `Failed to start agent for Goal #${goal.id} — no model available`, 'agent-fail');
        console.error(`[MissionExecutor] Failed to start agent for ${mission.id} goal #${goal.id} — no model`);
        return false;
    }

    console.log(`[MissionExecutor] Got model, executing agent for ${mission.id} goal #${goal.id}`);
    try {
        executeAgentInBackground(task, model);
    } catch (err) {
        goal.status = 'pending';
        mission.agents.pop();
        logMission(mission, `Agent spawn crashed for Goal #${goal.id}: ${err}`, 'agent-fail');
        console.error(`[MissionExecutor] Agent spawn crashed:`, err);
        return false;
    }

    console.log(`[MissionExecutor] 🚀 Spawned agent ${task.id.substring(0, 8)} for ${mission.id} goal #${goal.id}`);
    return true;
}

function detectStuckAgents(missions: Mission[]): boolean {
    let changed = false;
    const allTasks = listTasks();

    for (const mission of missions) {
        if (mission.status !== 'active') continue;

        for (const agent of mission.agents) {
            // Find the corresponding goal
            const goal = mission.goals.find(g => String(g.id) === String(agent.goalId));
            if (!goal || (goal.status !== 'in-progress' && goal.status !== 'active')) continue;

            // Skip goals handled by Alma chat takeover — they have no task in the task manager
            if (goal.note?.includes('[chat-takeover]')) continue;

            const task = allTasks.find(t => t.id === agent.taskId);

            // Orphan detection: task doesn't exist in memory (e.g. after HMR/restart)
            if (!task) {
                const agentAge = Date.now() - new Date(agent.assignedAt).getTime();
                if (agentAge > 60_000) {
                    // Check if another agent already completed this goal (don't reset a done goal)
                    const otherCompleted = mission.agents.some(a => {
                        if (String(a.goalId) !== String(agent.goalId) || a.taskId === agent.taskId) return false;
                        const otherTask = allTasks.find(t => t.id === a.taskId);
                        return otherTask?.status === 'completed' && otherTask?.result?.success;
                    });
                    if (otherCompleted) continue; // Another agent finished this goal, skip

                    goal.status = 'pending';
                    logMission(
                        mission,
                        `Orphan agent ${agent.taskId.substring(0, 8)} (goal #${goal.id}) — task lost after restart, resetting goal`,
                        'agent-orphan',
                        agent.taskId
                    );
                    console.log(`[MissionExecutor] 👻 Orphan agent ${agent.taskId.substring(0, 8)} on ${mission.id} goal #${goal.id} — resetting`);
                    changed = true;
                }
                continue;
            }

            if (task.status !== 'running') continue;

            const runTime = Date.now() - new Date(task.createdAt).getTime();
            if (runTime > STUCK_AGENT_THRESHOLD_MS) {
                // Mark as failed so it will be retried or blocked
                updateTaskResult(task.id, {
                    success: false,
                    result: '',
                    error: `Agent stuck for ${Math.round(runTime / 60000)} minutes — killed by executor`,
                    completedAt: new Date().toISOString(),
                });
                logMission(mission, `Agent ${task.id.substring(0, 8)} killed — stuck for ${Math.round(runTime / 60000)}min`, 'agent-stuck', task.id);
                console.log(`[MissionExecutor] ⏰ Killed stuck agent ${task.id.substring(0, 8)} on ${mission.id}`);
                changed = true;
            }
        }
    }

    return changed;
}

/**
 * Main execution loop — called on timer
 */
export async function executeMissionCycle(): Promise<void> {
    const missions = readMissions();
    if (missions.length === 0) return;

    let changed = false;

    // Step 1: Auto-activate pending missions
    for (const m of missions) {
        if (m.status === 'pending') {
            m.status = 'active';
            logMission(m, 'Auto-activated by mission executor', 'auto-activate');
            console.log(`[MissionExecutor] ▶️ Auto-activated mission ${m.id}`);
            changed = true;
        }
    }

    // Step 2: Check completed agents and update goal statuses
    if (checkAndUpdateCompletedAgents(missions)) {
        changed = true;
    }

    // Step 3: Detect and kill stuck agents
    if (detectStuckAgents(missions)) {
        changed = true;
    }

    // Step 4: For each active mission with capacity, spawn agent for next pending goal
    const allTasks = listTasks();
    const globalRunning = allTasks.filter(t => t.status === 'running' || t.status === 'created').length;

    for (const m of missions) {
        if (m.status !== 'active') continue;
        if (globalRunning >= MAX_GLOBAL_CONCURRENT_AGENTS) {
            console.log(`[MissionExecutor] Global agent limit reached (${globalRunning}/${MAX_GLOBAL_CONCURRENT_AGENTS}), skipping ${m.id}`);
            break;
        }

        const mRunning = getRunningAgentCount(m);
        if (mRunning >= MAX_CONCURRENT_AGENTS_PER_MISSION) continue;

        const nextGoal = getNextPendingGoal(m);
        if (!nextGoal) continue;

        if (await spawnAgentForGoal(m, nextGoal)) {
            changed = true;
        }
    }

    // Step 5: Handle stuck missions — no running agents, no pending goals available, mission still active
    for (const m of missions) {
        if (m.status !== 'active') continue;
        const mRunning = getRunningAgentCount(m);
        if (mRunning > 0) continue; // agents are working, not stuck

        const pendingGoals = m.goals.filter(g => g.status === 'pending');
        const blockedGoals = m.goals.filter(g => g.status === 'blocked');
        const doneGoals = m.goals.filter(g => g.status === 'done');
        const inProgressGoals = m.goals.filter(g => g.status === 'in-progress' || g.status === 'active');

        // No running agents and no in-progress goals — mission is stuck
        if (inProgressGoals.length === 0) {
            if (pendingGoals.length === 0 && blockedGoals.length > 0) {
                // All remaining goals are blocked — keep mission active, notify owner for manual review
                // Missions should never be auto-cancelled; they either complete or require explicit user action
                console.log(
                    `[MissionExecutor] ⚠️ Mission ${m.id} stalled — ${blockedGoals.length} blocked, ${doneGoals.length}/${m.goals.length} done. Waiting for manual retry.`
                );
                logMission(
                    m,
                    `Mission stalled — ${blockedGoals.length} goal(s) blocked, ${doneGoals.length}/${m.goals.length} completed. Use Retry button in Mission Control to resume.`,
                    'warning'
                );
                changed = true;
            } else if (pendingGoals.length > 0 && !getNextPendingGoal(m)) {
                // Has pending goals but getNextPendingGoal returns null (all exhausted attempts)
                // Reset attempt counts and try again — don't give up silently
                console.log(`[MissionExecutor] 🔄 Mission ${m.id} has ${pendingGoals.length} pending goals but all exhausted — resetting retry counters`);
                for (const g of pendingGoals) {
                    goalRetries.delete(`${m.id}:${g.id}`);
                }
                logMission(m, `Reset retry counters for ${pendingGoals.length} pending goals`, 'retry-reset');
                changed = true;
            }
        }
    }

    if (changed) {
        writeMissions(missions);
    }
}

// Timer handle
let timer: ReturnType<typeof setInterval> | null = null;
let running = false;
let pendingTrigger = false;

async function runCycleSafe(): Promise<void> {
    if (running) {
        pendingTrigger = true;
        return;
    }
    running = true;
    try {
        await executeMissionCycle();
    } catch (err) {
        console.error('[MissionExecutor] Cycle failed:', err);
    } finally {
        running = false;
        if (pendingTrigger) {
            pendingTrigger = false;
            // Re-run after a brief delay to batch rapid events
            setTimeout(() => runCycleSafe(), 3000);
        }
    }
}

/**
 * Event-driven trigger: call this when a task completes, fails, or a mission changes.
 * Debounced to avoid rapid re-entries.
 */
let eventDebounce: ReturnType<typeof setTimeout> | null = null;
export function triggerMissionCheck(): void {
    if (eventDebounce) clearTimeout(eventDebounce);
    eventDebounce = setTimeout(() => {
        eventDebounce = null;
        console.log('[MissionExecutor] Event-triggered cycle');
        runCycleSafe();
    }, 2000); // 2s debounce for batching rapid completion events
}

/**
 * Startup reconciliation: ensure mission/goal/task states are consistent
 * after a restart. Processes die but state files persist — this fixes the gap.
 */
function reconcileOnStartup(): void {
    const missions = readMissions();
    const allTasks = listTasks();
    let changed = false;

    for (const mission of missions) {
        if (mission.status !== 'active') continue;

        for (const goal of mission.goals) {
            // Fix goals stuck in 'in-progress' with no live agent
            if (goal.status === 'in-progress' || goal.status === 'active') {
                const goalAgents = mission.agents.filter(a => String(a.goalId) === String(goal.id));
                const hasLiveAgent = goalAgents.some(a => {
                    const task = allTasks.find(t => t.id === a.taskId);
                    return task && (task.status === 'running' || task.status === 'created');
                });

                if (!hasLiveAgent) {
                    // No live agent for this in-progress goal — reset to pending
                    console.log(`[MissionExecutor] 🔧 Reconcile: goal #${goal.id} of ${mission.id} was in-progress with no live agent → pending`);
                    goal.status = 'pending';
                    goal.note = (goal.note || '') + ' [reset after restart]';
                    changed = true;
                }
            }
        }

        // Reset retry counters for all goals (fresh start after restart)
        for (const goal of mission.goals) {
            goalRetries.delete(`${mission.id}:${goal.id}`);
        }
    }

    if (changed) {
        writeMissions(missions);
    }

    const resetGoals = missions.reduce((n, m) => n + m.goals.filter(g => g.note?.includes('[reset after restart]')).length, 0);
    console.log(`[MissionExecutor] Startup reconciliation: ${resetGoals} goals reset, retry counters cleared`);
}

export function startMissionExecutor(): void {
    if (timer) return;
    console.log(`[MissionExecutor] Started — event-driven + ${CHECK_INTERVAL_MS / 1000}s safety interval`);

    // Step 0: Reconcile state after restart
    reconcileOnStartup();

    // Register event-driven trigger: when ANY task completes, check missions
    onTaskCompletion(taskId => {
        console.log(`[MissionExecutor] Task ${taskId.substring(0, 8)} completed → triggering mission check`);
        triggerMissionCheck();
    });

    // Run first cycle shortly after startup (gives reconciliation time to settle)
    setTimeout(() => runCycleSafe(), 5_000);

    // Safety net: periodic check for missed events
    timer = setInterval(() => runCycleSafe(), CHECK_INTERVAL_MS);
}

/**
 * Manually retry a blocked/failed goal — resets it to pending and clears retry counter.
 */
export function retryMissionGoal(missionId: string, goalId: string | number): { success: boolean; error?: string } {
    const missions = readMissions();
    const mission = missions.find(m => m.id === missionId);
    if (!mission) return { success: false, error: 'Mission not found' };

    const goal = mission.goals.find(g => String(g.id) === String(goalId));
    if (!goal) return { success: false, error: 'Goal not found' };

    if (goal.status !== 'blocked') {
        return { success: false, error: `Goal status is '${goal.status}', only blocked goals can be retried` };
    }

    // Reset goal to pending
    goal.status = 'pending';
    goal.note = (goal.note || '') + ' [manual retry]';

    // Clear retry counter so the executor will pick it up
    goalRetries.delete(`${missionId}:${goalId}`);

    // Remove old agent entries for this goal so getNextPendingGoal won't
    // count them toward the attempt limit and immediately re-block
    mission.agents = mission.agents.filter(a => String(a.goalId) !== String(goalId));

    logMission(mission, `Goal #${goalId} manually retried by user`, 'goal-retry');
    mission.updatedAt = new Date().toISOString();

    // Ensure mission is active so the executor will process it
    if (mission.status !== 'active') {
        mission.status = 'active';
        logMission(mission, 'Mission reactivated for manual retry');
    }

    writeMissions(missions);

    // Trigger immediate mission check
    triggerMissionCheck();

    return { success: true };
}

export function reactivateMission(missionId: string): { success: boolean; error?: string; reactivated?: number } {
    const missions = readMissions();
    const mission = missions.find(m => m.id === missionId);
    if (!mission) return { success: false, error: 'Mission not found' };

    if (mission.status !== 'cancelled') {
        return { success: false, error: `Mission status is '${mission.status}', only cancelled missions can be reactivated` };
    }

    // Reset all blocked goals to pending
    let reactivated = 0;
    for (const goal of mission.goals) {
        if (goal.status === 'blocked') {
            goal.status = 'pending';
            goal.note = (goal.note || '') + ' [reactivated]';
            goalRetries.delete(`${missionId}:${goal.id}`);
            reactivated++;
        }
    }

    mission.status = 'active';
    mission.summary = null;
    mission.updatedAt = new Date().toISOString();
    mission.completedAt = null;

    logMission(mission, `Mission reactivated — ${reactivated} blocked goal(s) reset to pending`, 'mission-reactivate');
    console.log(`[MissionExecutor] 🔄 Mission ${missionId} reactivated — ${reactivated} goals reset`);

    writeMissions(missions);
    triggerMissionCheck();

    return { success: true, reactivated };
}

export function stopMissionExecutor(): void {
    if (timer) {
        clearInterval(timer);
        timer = null;
        console.log('[MissionExecutor] Stopped');
    }
}
