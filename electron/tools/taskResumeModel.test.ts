import { describe, expect, it, vi, beforeEach } from 'vitest';
import { mkdtempSync, rmSync } from 'node:fs';
import os from 'node:os';
import path from 'node:path';

/** 验证 Task 工具 resume 时显式传入新 model 能覆盖旧模型并按规则处理思考强度。 */
describe('taskTool resume model override', () => {
    let tmpDir: string;

    beforeEach(() => {
        tmpDir = mkdtempSync(path.join(os.tmpdir(), 'alma-task-resume-model-'));
        vi.resetModules();
    });

    it('updates task.model and clears stale reasoningEffort when resuming with a new caller model', async () => {
        const executed: Array<{ id: string; model?: string; reasoningEffort?: string; reasoningEffortFromCaller?: boolean }> = [];
        vi.doMock('../paths', () => ({
            getAlmaConfigDir: () => tmpDir,
        }));
        vi.doMock('./taskResolve', () => ({
            resolveTaskInputs: vi.fn(async (input: { model?: string; subagent_type?: string }) => ({
                managedAgent: null,
                subagentType: input.subagent_type || 'general-purpose',
                model: input.model,
                fromCaller: Boolean(input.model),
            })),
        }));
        vi.doMock('./agentExecutor', () => ({
            executeAgentWithCurrentModel: vi.fn(async (task: { id: string; model?: string; reasoningEffort?: string; reasoningEffortFromCaller?: boolean }) => {
                executed.push({
                    id: task.id,
                    model: task.model,
                    reasoningEffort: task.reasoningEffort,
                    reasoningEffortFromCaller: task.reasoningEffortFromCaller,
                });
                return { success: true, result: 'ok' };
            }),
            executeAgentInBackgroundWithCurrentModel: vi.fn(),
            isAgentRunning: () => false,
            promoteForegroundRun: () => false,
        }));
        vi.doMock('./subagentControl', () => ({
            isSubagentLive: async () => false,
        }));
        vi.doMock('./subagentContext', () => ({
            getSubagentExecutionInfo: () => ({ threadId: 't-1', parentMessageId: 'm-1' }),
        }));
        vi.doMock('./agentCrewService', () => ({
            registerTaskCrewContext: () => ({ missionId: undefined, runId: undefined, handoffId: undefined }),
            syncTaskResultToCrew: vi.fn(),
            syncTaskStatusToCrew: vi.fn(),
        }));
        vi.doMock('../database-sqlite', () => ({
            databaseService: {},
        }));

        const { createTask, updateTaskStatus, getTask } = await import('./taskManager');
        const { taskTool } = await import('./task');

        const created = createTask('initial', 'step 1', 'coder', 'acp1:gemini-4-hydrogen', undefined, false, {
            reasoningEffort: 'xhigh',
            reasoningEffortFromCaller: true,
        });
        updateTaskStatus(created.id, 'failed');

        await (taskTool.execute as Function)(
            {
                description: 'resume with helium',
                prompt: 'continue',
                subagent_type: 'coder',
                model: 'acp1:gemini-helium',
                resume: created.id,
            },
            { toolCallId: 'tc-1' }
        );

        expect(executed).toHaveLength(1);
        expect(executed[0].id).toBe(created.id);
        expect(executed[0].model).toBe('acp1:gemini-helium');
        expect(executed[0].reasoningEffort).toBeUndefined();
        expect(executed[0].reasoningEffortFromCaller).toBe(false);
        expect(getTask(created.id)?.model).toBe('acp1:gemini-helium');

        await (taskTool.execute as Function)(
            {
                description: 'resume with helium high',
                prompt: 'continue 2',
                subagent_type: 'coder',
                model: 'acp1:gemini-helium',
                reasoning_effort: 'high',
                resume: created.id,
            },
            { toolCallId: 'tc-2' }
        );

        expect(executed).toHaveLength(2);
        expect(executed[1].model).toBe('acp1:gemini-helium');
        expect(executed[1].reasoningEffort).toBe('high');
        expect(executed[1].reasoningEffortFromCaller).toBe(true);

        rmSync(tmpDir, { recursive: true, force: true });
    });
});
