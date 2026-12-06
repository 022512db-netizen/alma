import { databaseService } from '../database-sqlite';
import {
    normalizeAgentHandoffPacket,
    summarizeAgentCrewMarkdown,
    summarizeAgentCrewText,
    type AgentHandoffPacket,
    type HarnessPhase,
    type HarnessRole,
} from '../../shared/lib/agentCrew';
import { toolHooksContext } from './toolHooks';

function parseParentTaskId(sessionId?: string): string | undefined {
    if (!sessionId?.startsWith('subagent:')) {
        return undefined;
    }

    const taskId = sessionId.slice('subagent:'.length).trim();
    return taskId || undefined;
}

export function getParentAgentTaskIdFromContext(): string | undefined {
    return parseParentTaskId(toolHooksContext.getContext()?.sessionId);
}

export function registerTaskCrewContext(params: {
    taskId: string;
    threadId?: string;
    rootMessageId?: string;
    description: string;
    prompt: string;
    agentId: string;
    agentName: string;
    executionMode: string;
    model?: string;
    handoff?: Partial<AgentHandoffPacket>;
}): { missionId?: string; runId?: string; handoffId?: string; parentRunId?: string } {
    if (!params.threadId || !params.rootMessageId) {
        return {};
    }

    if (!databaseService.getSqlite()) {
        return {};
    }

    try {
        const mission = databaseService.getOrCreateAgentMission({
            threadId: params.threadId,
            rootMessageId: params.rootMessageId,
            title: summarizeAgentCrewText(params.description, 72) || params.agentName,
            objective: summarizeAgentCrewMarkdown(params.prompt, 480),
        });

        const parentTaskId = getParentAgentTaskIdFromContext();
        const parentRun = parentTaskId ? databaseService.getAgentRunByTaskId(parentTaskId) : undefined;
        const inputSummary = summarizeAgentCrewMarkdown(params.prompt, 240);
        const packet = normalizeAgentHandoffPacket(params.handoff, params.description, params.prompt);
        const existingRun = databaseService.getAgentRunByTaskId(params.taskId);

        if (existingRun) {
            if (existingRun.spawnedByHandoffId) {
                databaseService.updateAgentHandoff(existingRun.spawnedByHandoffId, {
                    packet,
                    status: 'accepted',
                    resultSummary: null,
                    ...(parentRun ? { fromRunId: parentRun.id } : {}),
                });
            }

            const updatedRun = databaseService.updateAgentRun(existingRun.id, {
                agentId: params.agentId,
                agentName: params.agentName,
                parentRunId: parentRun?.id || null,
                executionMode: params.executionMode,
                model: params.model || null,
                status: 'queued',
                inputSummary,
                outputSummary: null,
            });

            return {
                missionId: mission.id,
                runId: updatedRun?.id || existingRun.id,
                handoffId: existingRun.spawnedByHandoffId || undefined,
                parentRunId: parentRun?.id,
            };
        }

        const handoff = databaseService.createAgentHandoff({
            missionId: mission.id,
            fromRunId: parentRun?.id || null,
            toAgentId: params.agentId,
            toAgentName: params.agentName,
            status: 'created',
            packet,
        });

        const run = databaseService.createAgentRun({
            missionId: mission.id,
            taskId: params.taskId,
            agentId: params.agentId,
            agentName: params.agentName,
            parentRunId: parentRun?.id || null,
            spawnedByHandoffId: handoff.id,
            executionMode: params.executionMode,
            model: params.model || null,
            status: 'queued',
            inputSummary,
        });

        return {
            missionId: mission.id,
            runId: run.id,
            handoffId: handoff.id,
            parentRunId: parentRun?.id,
        };
    } catch (error) {
        console.warn('[AgentCrew] Failed to register task crew context:', error);
        return {};
    }
}

export function syncTaskStatusToCrew(taskId: string, status: 'created' | 'resumed' | 'running' | 'completed' | 'failed'): void {
    if (!databaseService.getSqlite()) {
        return;
    }

    const runStatus = status === 'running' ? 'running' : status === 'failed' ? 'failed' : status === 'completed' ? 'completed' : 'queued';

    try {
        databaseService.updateAgentRunByTaskId(taskId, {
            status: runStatus,
        });
    } catch (error) {
        console.warn('[AgentCrew] Failed to sync task status:', error);
    }
}

export function syncTaskResultToCrew(taskId: string, result: { success: boolean; result: string; error?: string }): void {
    if (!databaseService.getSqlite()) {
        return;
    }

    try {
        databaseService.updateAgentRunByTaskId(taskId, {
            status: result.success ? 'completed' : 'failed',
            outputSummary: summarizeAgentCrewMarkdown(result.result || result.error || '', 280),
        });
    } catch (error) {
        console.warn('[AgentCrew] Failed to sync task result:', error);
    }
}

/**
 * Crew runs a restart cut off. taskManager settles their task records as it
 * loads, before the database is open, so their crew rows stayed queued or
 * running and the Crew panel kept counting them active (Discord:
 * SongRenShuo: "13 个活跃" with 9 really running). Called once the database
 * is open; a run still going (one Go drives through a Node restart) is kept.
 */
export function settleCutOffCrewRuns(isLive: (taskId: string) => boolean): number {
    const sqlite = databaseService.getSqlite();
    if (!sqlite) return 0;
    let n = 0;
    try {
        const rows = sqlite.prepare("SELECT task_id AS taskId FROM agent_runs WHERE status IN ('queued', 'running')").all() as { taskId: string }[];
        for (const { taskId } of rows) {
            if (isLive(taskId)) continue;
            syncTaskResultToCrew(taskId, { success: false, result: '', error: 'Process terminated on app restart' });
            n++;
        }
    } catch (error) {
        console.warn('[AgentCrew] Failed to settle cut-off runs:', error);
    }
    return n;
}

export function syncHarnessPhase(missionId: string, phase: HarnessPhase, sprintId?: string): void {
    if (!databaseService.getSqlite()) {
        return;
    }

    try {
        databaseService.updateAgentMission(missionId, {
            currentPhase: phase,
            currentSprintId: sprintId || null,
        });
    } catch (error) {
        console.warn('[AgentCrew] Failed to sync harness phase:', error);
    }
}

export function registerHarnessRunContext(params: {
    taskId: string;
    missionId: string;
    harnessRole: HarnessRole;
    sprintId?: string;
    attemptNumber?: number;
}): void {
    if (!databaseService.getSqlite()) {
        return;
    }

    try {
        const run = databaseService.getAgentRunByTaskId(params.taskId);
        if (run) {
            databaseService.updateAgentRun(run.id, {
                harnessRole: params.harnessRole,
                sprintId: params.sprintId || null,
                attemptNumber: params.attemptNumber || null,
            });
        }
    } catch (error) {
        console.warn('[AgentCrew] Failed to register harness run context:', error);
    }
}
