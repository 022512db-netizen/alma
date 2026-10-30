import { describe, expect, it } from 'vitest';
import { AUTO_TOOL_SELECTION, mcpServersOfTools } from './tools';

const mcpTools = [
    { id: 'github__list_issues', serverName: 'github' },
    { id: 'github__create_issue', serverName: 'github' },
    { id: 'linear__get_issue', serverName: 'linear' },
];

describe('mcpServersOfTools', () => {
    it('names each server that has a tool in the selection, once', () => {
        expect(mcpServersOfTools(['Read', 'github__list_issues', 'github__create_issue'], mcpTools)).toEqual(['github']);
        expect(mcpServersOfTools(['Read', 'Bash'], mcpTools)).toEqual([]);
    });

    it('selects no server in auto mode', () => {
        expect(mcpServersOfTools(AUTO_TOOL_SELECTION, mcpTools)).toEqual([]);
    });
});
