import { readFileTool } from './readFile';
import { writeFileTool } from './writeFile';
import { editFileTool } from './editFile';
import { globTool } from './glob';
import { bashTool } from './bash';
import { grepTool } from './grep';
import { webSearchTool } from './webSearch';
import { fetchUrlTool } from './fetchUrl';
import { WORKSPACE_ROOT } from './utils';

export const builtInTools = {
    read_file: readFileTool,
    write_file: writeFileTool,
    edit_file: editFileTool,
    glob: globTool,
    bash: bashTool,
    grep: grepTool,
    web_search: webSearchTool,
    fetch: fetchUrlTool,
} as const;

export type BuiltInToolSet = typeof builtInTools;
export { WORKSPACE_ROOT };
