import { taskTool } from './task';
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
import { appleScriptTool, isMacOS } from './appleScript';
import { WORKSPACE_ROOT } from './utils';

// Base tools available on all platforms
const baseTools = {
    Task: taskTool,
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
};

// macOS-specific tools
const macOSTools = {
    AppleScript: appleScriptTool,
};

// Export all tools - macOS tools only included on macOS
export const builtInTools = isMacOS() ? { ...baseTools, ...macOSTools } : baseTools;

export type BuiltInToolSet = typeof builtInTools;
export { WORKSPACE_ROOT };
