import { readFileTool } from './readFile';
import { writeFileTool } from './writeFile';
import { editFileTool } from './editFile';
import { listFilesTool } from './listFiles';
import { bashTool } from './bash';
import { searchTool } from './search';
import { webSearchTool } from './webSearch';
import { fetchUrlTool } from './fetchUrl';
import { WORKSPACE_ROOT } from './utils';

export const builtInTools = {
    read_file: readFileTool,
    write_file: writeFileTool,
    edit_file: editFileTool,
    ls: listFilesTool,
    bash: bashTool,
    search: searchTool,
    web_search: webSearchTool,
    fetch: fetchUrlTool,
} as const;

export type BuiltInToolSet = typeof builtInTools;
export { WORKSPACE_ROOT };
