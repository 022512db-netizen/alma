module.exports = {
    root: true,
    env: { browser: true, es2020: true },
    extends: ['eslint:recommended', 'plugin:@typescript-eslint/recommended', 'plugin:react-hooks/recommended', 'plugin:prettier/recommended'],
    // community-api / community-web are independent sub-projects with their own
    // tsconfig + lint setup (like `website`); the root type-aware lint can't
    // process them. relay-server is plain Node/Worker JS, linted separately.
    ignorePatterns: ['dist', '.eslintrc.cjs', 'website', 'community-api', 'community-web', 'relay-server'],
    parser: '@typescript-eslint/parser',
    plugins: ['react-refresh'],
    rules: {
        'react-refresh/only-export-components': ['warn', { allowConstantExport: true }],
        // Standard convention — underscore-prefix marks intentionally-unused
        // args/vars (common when callback signatures are fixed by a third-party
        // type, e.g. MCP SDK's (args, extra) pattern).
        '@typescript-eslint/no-unused-vars': ['error', { argsIgnorePattern: '^_', varsIgnorePattern: '^_', caughtErrorsIgnorePattern: '^_' }],
    },
    overrides: [
        {
            // Guardrail against a recurring bug family: absolute public-asset paths
            // ("/AppIcons/…", "/fonts/…") resolve fine under the Vite dev server but
            // break to filesystem root under file:// in PACKAGED builds (broken
            // title-bar icon, missing fonts). Renderer code must import the asset so
            // Vite bundles and rewrites the URL:
            //   import almaIcon from '@/../public/AppIcons/alma.png';
            files: ['src/**/*.ts', 'src/**/*.tsx'],
            rules: {
                'no-restricted-syntax': [
                    'error',
                    {
                        selector: 'Literal[value=/^\\/(AppIcons|fonts)\\//]',
                        message:
                            'Absolute public-asset paths break under file:// in packaged builds (dev-only illusion). Import the asset instead: import icon from "@/../public/AppIcons/…" — Vite rewrites the URL for both dev and production.',
                    },
                ],
            },
        },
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
