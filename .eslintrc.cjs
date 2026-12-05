module.exports = {
    root: true,
    env: { browser: true, es2020: true },
    extends: ['eslint:recommended', 'plugin:@typescript-eslint/recommended', 'plugin:react-hooks/recommended', 'plugin:prettier/recommended'],
    // website has its own tsconfig + lint setup; the root type-aware lint can't
    // process it. relay-server is plain Node/Worker JS, linted separately.
    ignorePatterns: ['dist', '.eslintrc.cjs', 'website', 'relay-server'],
    parser: '@typescript-eslint/parser',
    rules: {
        // Standard convention — underscore-prefix marks intentionally-unused
        // args/vars (common when callback signatures are fixed by a third-party
        // type, e.g. MCP SDK's (args, extra) pattern).
        '@typescript-eslint/no-unused-vars': ['error', { argsIgnorePattern: '^_', varsIgnorePattern: '^_', caughtErrorsIgnorePattern: '^_' }],
    },
    overrides: [
        {
            // Guardrail against a recurring bug: the raw getModelCapabilities()/…Sync() are
            // AUTO-DETECT ONLY and silently ignore the user's per-model capabilityOverrides
            // (Context Window, Max Output Tokens, Tool Calling, Reasoning, …). Any code that
            // has a providerId must go through resolveModelCapabilities() so overrides are
            // always honored. The few files that genuinely have no provider context (the
            // capability machinery itself, the sanctioned resolver, and the header-only proxy
            // layer) are exempted below.
            files: ['electron/**/*.ts'],
            excludedFiles: [
                // The capability machinery itself, and the sanctioned resolver that wraps it.
                // Everywhere else must go through resolveModelCapabilities(providerId, modelId).
                'electron/model-capabilities.ts',
                'electron/resolve-model-capabilities.ts',
            ],
            rules: {
                'no-restricted-syntax': [
                    'error',
                    {
                        selector: 'CallExpression[callee.name=/^getModelCapabilities(Sync)?$/]',
                        message:
                            "getModelCapabilities() ignores the user's capabilityOverrides. Use resolveModelCapabilities(providerId, modelId) from ./resolve-model-capabilities so overrides are honored. (If you truly have no provider context, add an eslint-disable with a reason.)",
                    },
                ],
            },
        },
    ],
};
