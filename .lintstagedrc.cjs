// Lint staged .ts/.tsx with the root ESLint config, but skip the independent
// sub-projects (community-api / community-web / relay-server / website /
// desktop-native, the Go app with its vendored mygo TS) — they
// have their own tsconfig/lint and the root type-aware lint can't process
// them. Passing them explicitly would also trip `--max-warnings 0` with an
// "ignored file" warning, so we filter them out before invoking eslint.
const IGNORED = /(?:^|\/)(?:community-api|community-web|relay-server|website|desktop-native)\//;

module.exports = {
    '*.{ts,tsx}': files => {
        const targets = files.filter(f => !IGNORED.test(f));
        if (targets.length === 0) return [];
        return [`eslint --max-warnings 0 ${targets.map(f => JSON.stringify(f)).join(' ')}`];
    },
};
