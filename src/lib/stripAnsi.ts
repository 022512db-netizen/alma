// Remove ANSI escape sequences (colors, cursor moves, etc.) from a string so
// terminal output renders as clean text instead of `[0m [1m…` garbage.
// Covers the common CSI sequences emitted by build tools (vite, tsc, npm).
// eslint-disable-next-line no-control-regex
const ANSI_REGEX = new RegExp('[\\u001B\\u009B][[()#;?]*(?:[0-9]{1,4}(?:;[0-9]{0,4})*)?[0-9A-PR-TZcf-ntqry=><~]', 'g');

export function stripAnsi(input: string): string {
    if (!input) return input;
    return input.replace(ANSI_REGEX, '');
}
