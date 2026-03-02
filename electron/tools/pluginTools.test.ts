import { describe, expect, test } from 'vitest';

import { apiNameToPluginToolId, pluginToolIdToApiName } from './pluginTools';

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
