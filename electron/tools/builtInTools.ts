import { taskTool } from './task';
import { taskOutputTool } from './taskOutput';
import { bashTool } from './bash';
import { globTool } from './glob';
import { grepTool } from './grep';
import { readTool } from './read';
import { editTool } from './edit';
import { writeTool } from './write';
import { notebookEditTool } from './notebookEdit';
import { webFetchTool } from './webFetch';
import { webSearchTool } from './webSearch';
import { todoWriteTool } from './todoWrite';
import { bashOutputTool } from './bashOutput';
import { killShellTool } from './killShell';
import { enterPlanModeTool } from './enterPlanMode';
import { exitPlanModeTool } from './exitPlanMode';
import { skillTool } from './skill';
import { slashCommandTool } from './slashCommand';
import { recallTool } from './recall';
import { operateMemoryTool } from './operateMemory';
import { toolSearchTool } from './toolSearch';
import { attemptCompletionTool } from './attemptCompletion';
import { readThreadTool } from './readThread';
import { createThreadTool } from './createThread';
import { deleteThreadTool } from './deleteThread';
import { searchThreadTool } from './searchThread';
import { setReactionTool } from './setReaction';
import { sendVoiceTool } from './sendVoice';
import { screenshotTool } from './screenshot';
import { updateSettingsTool } from './updateSettings';
import { readSettingsTool } from './readSettings';
import { WORKSPACE_ROOT } from './utils';
import { wrapToolsWithHooks } from './toolHooks';

const rawBuiltInTools = {
    Task: taskTool,
    TaskOutput: taskOutputTool,
    Bash: bashTool,
    Glob: globTool,
    Grep: grepTool,
    Read: readTool,
    Edit: editTool,
    Write: writeTool,
    NotebookEdit: notebookEditTool,
    WebFetch: webFetchTool,
    WebSearch: webSearchTool,
    TodoWrite: todoWriteTool,
    BashOutput: bashOutputTool,
    KillShell: killShellTool,
    EnterPlanMode: enterPlanModeTool,
    ExitPlanMode: exitPlanModeTool,
    Skill: skillTool,
    SlashCommand: slashCommandTool,
    Recall: recallTool,
    OperateMemory: operateMemoryTool,
    ToolSearch: toolSearchTool,
    AttemptCompletion: attemptCompletionTool,
    ReadThread: readThreadTool,
    CreateThread: createThreadTool,
    DeleteThread: deleteThreadTool,
    SearchThread: searchThreadTool,
    SetReaction: setReactionTool,
    SendVoice: sendVoiceTool,
    Screenshot: screenshotTool,
    UpdateSettings: updateSettingsTool,
    ReadSettings: readSettingsTool,
};

// Wrap all built-in tools with plugin hook triggers
export const builtInTools = wrapToolsWithHooks(rawBuiltInTools);

export type BuiltInToolSet = typeof builtInTools;
export { WORKSPACE_ROOT };
