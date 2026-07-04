module.exports = {
  root: true,
  env: { browser: true, es2020: true },
  extends: [
    'eslint:recommended',
    'plugin:@typescript-eslint/recommended',
    'plugin:react-hooks/recommended',
    'plugin:prettier/recommended',
  ],
  // community-api / community-web are independent sub-projects with their own
  // tsconfig + lint setup (like `website`); the root type-aware lint can't
  // process them. relay-server is plain Node/Worker JS, linted separately.
  ignorePatterns: ['dist', '.eslintrc.cjs', 'website', 'community-api', 'community-web', 'relay-server'],
  parser: '@typescript-eslint/parser',
  plugins: ['react-refresh'],
  rules: {
    'react-refresh/only-export-components': [
      'warn',
      { allowConstantExport: true },
    ],
    // Standard convention — underscore-prefix marks intentionally-unused
    // args/vars (common when callback signatures are fixed by a third-party
    // type, e.g. MCP SDK's (args, extra) pattern).
    '@typescript-eslint/no-unused-vars': [
      'error',
      { argsIgnorePattern: '^_', varsIgnorePattern: '^_', caughtErrorsIgnorePattern: '^_' },
    ],
  },
}
