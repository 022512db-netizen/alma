/**
 * Strip credentials out of tool results before they reach the model.
 *
 * Alma already *asks* the model not to repeat API keys, and that is the wrong
 * layer to rely on: by the time the model is deciding what to say, the key is
 * already in the transcript, in the database, and in whatever the user pastes
 * into a bug report. A user reading `~/.config/alma/mcp.json` during
 * troubleshooting put their GitHub PAT and Brave key straight into a
 * conversation that way.
 *
 * So this is mechanical and happens on the way in. It is deliberately narrow:
 * only shapes that are credentials and nothing else, plus config values whose
 * KEY says it is a secret. An agent that needs to *use* a token still can — it
 * passes through the shell, not through the model's context.
 */

/** Well-known credential formats. Matching one of these is not a guess. */
const CREDENTIAL_PATTERNS: Array<{ re: RegExp; keep: number }> = [
    { re: /\bgithub_pat_[A-Za-z0-9_]{20,}/g, keep: 11 }, // GitHub fine-grained PAT
    { re: /\bgh[pousr]_[A-Za-z0-9]{16,}/g, keep: 4 }, // GitHub classic tokens
    { re: /\bsk-ant-[A-Za-z0-9_-]{20,}/g, keep: 7 }, // Anthropic
    { re: /\bsk-proj-[A-Za-z0-9_-]{20,}/g, keep: 8 }, // OpenAI project
    { re: /\bsk-[A-Za-z0-9]{32,}/g, keep: 3 }, // OpenAI / compatible
    { re: /\bxox[baprs]-[A-Za-z0-9-]{10,}/g, keep: 5 }, // Slack
    { re: /\bAIza[A-Za-z0-9_-]{30,}/g, keep: 4 }, // Google
    { re: /\bBSA[A-Za-z0-9_-]{20,}/g, keep: 3 }, // Brave Search
    { re: /\bglpat-[A-Za-z0-9_-]{16,}/g, keep: 6 }, // GitLab
    { re: /\bnpm_[A-Za-z0-9]{30,}/g, keep: 4 }, // npm
    { re: /\bAKIA[0-9A-Z]{16}\b/g, keep: 4 }, // AWS access key id
    { re: /\bey[A-Za-z0-9_-]{10,}\.[A-Za-z0-9_-]{10,}\.[A-Za-z0-9_-]{10,}/g, keep: 6 }, // JWT
];

/**
 * `"api_key": "…"`, `token=…`, `Authorization: Bearer …` — the key names the
 * secret even when the value has no recognisable shape.
 */
const KEYED_SECRET_RE =
    /(["']?(?:api[_-]?key|apikey|access[_-]?token|auth[_-]?token|token|secret|password|passwd|client[_-]?secret)["']?\s*[:=]\s*["']?)([^\s"',;}]{16,})/gi;

/**
 * A value sitting after `token =` in source code is a variable, not a secret.
 * Redacting it makes reading code useless, which is how a safety measure turns
 * into a reason to switch it off — so a keyed value has to look like a
 * credential before it is treated as one.
 */
function looksLikeCredentialValue(value: string): boolean {
    if (!/\d/.test(value)) return false; // real keys carry digits; identifiers usually don't
    if (/^[A-Za-z_$][A-Za-z0-9_$]*(\.[A-Za-z_$][A-Za-z0-9_$]*)+$/.test(value)) return false; // process.env.FOO
    if (/^[A-Z][A-Z0-9_]*$/.test(value)) return false; // AN_ENV_NAME
    if (/^(null|true|false|undefined)$/i.test(value)) return false;
    if (/^(your[_-]|xxx|\.{3}|<|\$\{)/i.test(value)) return false; // placeholders
    return true;
}
const BEARER_RE = /\b(authorization\s*[:=]\s*["']?(?:bearer|token)\s+)([^\s"',}]{8,})/gi;

/** Keep a short prefix so the value stays identifiable without being usable. */
const mask = (value: string, keep: number): string => `${value.slice(0, keep)}…[redacted ${value.length} chars]`;

/** True when the text contains something worth redacting (cheap pre-check). */
export function containsSecret(text: string): boolean {
    return (
        CREDENTIAL_PATTERNS.some(p => {
            p.re.lastIndex = 0;
            return p.re.test(text);
        }) || hasKeyedSecret(text)
    );
}

function hasKeyedSecret(text: string): boolean {
    KEYED_SECRET_RE.lastIndex = 0;
    let m: RegExpExecArray | null;
    while ((m = KEYED_SECRET_RE.exec(text)) !== null) {
        if (looksLikeCredentialValue(m[2])) return true;
    }
    return false;
}

export function redactSecrets(text: string): string {
    if (!text) return text;
    let out = text;
    for (const { re, keep } of CREDENTIAL_PATTERNS) {
        re.lastIndex = 0;
        out = out.replace(re, m => mask(m, keep));
    }
    BEARER_RE.lastIndex = 0;
    out = out.replace(BEARER_RE, (_m, head: string, value: string) => `${head}${mask(value, 4)}`);
    KEYED_SECRET_RE.lastIndex = 0;
    out = out.replace(KEYED_SECRET_RE, (_m, head: string, value: string) => {
        if (value.includes('…[redacted')) return `${head}${value}`;
        if (!looksLikeCredentialValue(value)) return `${head}${value}`;
        return `${head}${mask(value, 3)}`;
    });
    return out;
}
