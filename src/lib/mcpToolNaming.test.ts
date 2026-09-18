import { describe, expect, it } from 'vitest';
import { mcpServerToolPrefix } from './mcpToolNaming';

describe('mcpServerToolPrefix', () => {
    it('matches the main process spelling of an MCP tool id prefix', () => {
        expect(mcpServerToolPrefix('github')).toBe('github');
        expect(mcpServerToolPrefix('GitHub MCP')).toBe('github-mcp');
        expect(mcpServerToolPrefix('my_server.v2')).toBe('my-server-v2');
        expect(mcpServerToolPrefix('--Weird__Name--')).toBe('weird-name');
    });
});
