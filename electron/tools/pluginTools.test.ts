import { describe, expect, test, vi } from 'vitest';

import { goTurnToolBlocker } from '../go-turn-bridge';
import { PLUGIN_TOOL_META, apiNameToPluginToolId, getPluginToolForAISDK, getPluginToolsForAISDK, pluginToolIdToApiName } from './pluginTools';

vi.mock('../plugins/context', () => {
    const echo = {
        id: 'b10-fixture.echo',
        pluginId: 'b10-fixture',
        description: 'Echo',
        parameters: { type: 'object', properties: { text: { type: 'string' } }, required: ['text'] },
        execute: async (params: any) => ({ echoed: params.text }),
    };
    return { getAllPluginTools: () => [echo], getPluginTool: (id: string) => (id === echo.id ? echo : undefined) };
});

describe('pluginTools API name mapping', () => {
    test('pluginToolIdToApiName produces OpenAI-safe names', () => {
        const apiName = pluginToolIdToApiName('hello-world.greet');
        expect(apiName).toBe('plugin--hello-world--greet');
        expect(apiName).toMatch(/^[a-zA-Z0-9_-]+$/);
    });

    test('apiNameToPluginToolId round-trips', () => {
        const original = 'some-plugin.some_tool-1';
        const apiName = pluginToolIdToApiName(original);
        expect(apiNameToPluginToolId(apiName)).toBe(original);
    });
});

describe('pluginTools go-bridge(turns) B10 tag', () => {
    test('converted plugin tools carry PLUGIN_TOOL_META, which a hook-wrapper spread keeps', async () => {
        const all = getPluginToolsForAISDK();
        const name = pluginToolIdToApiName('b10-fixture.echo');
        expect(all[name][PLUGIN_TOOL_META]).toEqual({ pluginId: 'b10-fixture', toolId: 'b10-fixture.echo' });
        const one = getPluginToolForAISDK('b10-fixture.echo');
        expect(one[PLUGIN_TOOL_META]).toEqual({ pluginId: 'b10-fixture', toolId: 'b10-fixture.echo' });
        // wrapToolsWithHooks: { ...tool, execute }
        const wrapped = { ...one, execute: async () => 'wrapped' };
        expect(goTurnToolBlocker({ [name]: wrapped }, new Set())).toBeNull();
        // An untagged foreign tool still keeps the turn in Node.
        const { [PLUGIN_TOOL_META]: _drop, ...untagged } = wrapped;
        expect(goTurnToolBlocker({ [name]: untagged }, new Set())).toBe(`tool:${name}`);
    });
});
