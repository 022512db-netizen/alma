/**
 * Tool input-schema normalization shared by APIServer.normalizeToolSchemas and
 * the built-in tool catalog the Go server reads (go-bridge(turntools),
 * server-go/internal/turntools/builtin_tools.json, recorded by
 * turn-tools.golden.test.ts).
 */

/**
 * Recursively ensures every object-type JSON schema has a `required` field.
 * OpenAI's API requires `required` to be an array, but zodSchema() from the
 * AI SDK omits it when all properties are optional.
 */
export function ensureSchemaRequired(schema: any): any {
    if (!schema || typeof schema !== 'object') return schema;

    const result = { ...schema };

    if (result.type === 'object' && !('required' in result)) {
        result.required = [];
    }

    if (result.properties) {
        const newProps: Record<string, any> = {};
        for (const [key, value] of Object.entries(result.properties)) {
            newProps[key] = ensureSchemaRequired(value);
        }
        result.properties = newProps;
    }

    if (result.items) {
        result.items = ensureSchemaRequired(result.items);
    }

    for (const compositeKey of ['anyOf', 'oneOf', 'allOf']) {
        if (Array.isArray(result[compositeKey])) {
            result[compositeKey] = result[compositeKey].map((s: any) => ensureSchemaRequired(s));
        }
    }

    return result;
}

/** Post-processes tool schemas in place (see ensureSchemaRequired). */
export function normalizeToolSchemas(tools: Record<string, any>): Record<string, any> {
    for (const tool of Object.values(tools)) {
        if (tool?.inputSchema?.jsonSchema) {
            const normalized = ensureSchemaRequired(tool.inputSchema.jsonSchema);
            // zodSchema() exposes jsonSchema as a getter, so we must redefine it
            Object.defineProperty(tool.inputSchema, 'jsonSchema', {
                value: normalized,
                writable: true,
                configurable: true,
            });
        }
    }
    return tools;
}
