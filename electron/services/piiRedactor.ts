/**
 * PII Redaction Engine
 *
 * Lightweight regex-based redaction layer that strips secrets, tokens,
 * credit-card numbers and other PII from OCR text before it hits SQLite.
 * Inspired by LittleBird's PII Redaction Engine (see reverse-engineering report §6).
 *
 * Each match is replaced with `[REDACTED:<kind>]` so downstream consumers
 * (embedder, analyzer, journal) never see raw secrets.
 */

// Bump this when patterns are added / changed so we can re-redact on upgrade.
export const PII_PATTERN_VERSION = 1;

export type PiiKind = 'API_KEY' | 'JWT' | 'BEARER_TOKEN' | 'CREDIT_CARD' | 'SSN' | 'PRIVATE_KEY' | 'PASSWORD';

interface PiiPattern {
    kind: PiiKind;
    regex: RegExp;
    /** If true, only applied when opts.aggressive is set */
    aggressive?: boolean;
    /** Optional validator — return true to confirm the match is real */
    validate?: (match: string) => boolean;
}

// ── Luhn check (credit card validation) ──────────────────────

function luhnCheck(digits: string): boolean {
    let sum = 0;
    let alternate = false;
    for (let i = digits.length - 1; i >= 0; i--) {
        let n = parseInt(digits[i], 10);
        if (alternate) {
            n *= 2;
            if (n > 9) n -= 9;
        }
        sum += n;
        alternate = !alternate;
    }
    return sum % 10 === 0;
}

// ── Patterns ─────────────────────────────────────────────────

const PATTERNS: PiiPattern[] = [
    // Private key blocks (must come before shorter patterns to avoid partial matches)
    {
        kind: 'PRIVATE_KEY',
        regex: /-----BEGIN [A-Z ]*PRIVATE KEY-----[\s\S]*?-----END [A-Z ]*PRIVATE KEY-----/g,
    },
    // Generic API keys
    { kind: 'API_KEY', regex: /sk-[A-Za-z0-9]{20,}/g },
    { kind: 'API_KEY', regex: /ghp_[A-Za-z0-9]{20,}/g },
    { kind: 'API_KEY', regex: /xoxb-[A-Za-z0-9-]+/g },
    { kind: 'API_KEY', regex: /AIza[0-9A-Za-z_-]{35}/g },
    { kind: 'API_KEY', regex: /AKIA[0-9A-Z]{16}/g },
    // JWT
    { kind: 'JWT', regex: /eyJ[A-Za-z0-9_-]+\.[A-Za-z0-9_-]+\.[A-Za-z0-9_-]+/g },
    // Bearer tokens
    { kind: 'BEARER_TOKEN', regex: /Bearer\s+[A-Za-z0-9._~+/=-]{20,}/g },
    // Credit card numbers (13-19 digits, possibly separated by spaces or dashes)
    {
        kind: 'CREDIT_CARD',
        regex: /\b(?:\d[ -]*?){13,19}\b/g,
        validate: (match: string) => {
            const digits = match.replace(/[^0-9]/g, '');
            return digits.length >= 13 && digits.length <= 19 && luhnCheck(digits);
        },
    },
    // SSN-like
    { kind: 'SSN', regex: /\b\d{3}-\d{2}-\d{4}\b/g },
    // Password patterns (aggressive mode only)
    {
        kind: 'PASSWORD',
        regex: /password["'\s:=]+\S{6,}/gi,
        aggressive: true,
    },
];

// ── Public API ───────────────────────────────────────────────

export interface RedactResult {
    redacted: string;
    hits: Record<string, number>;
}

export function redactPII(text: string, opts?: { aggressive?: boolean }): RedactResult {
    const aggressive = opts?.aggressive ?? false;
    const hits: Record<string, number> = {};
    let result = text;

    for (const pattern of PATTERNS) {
        if (pattern.aggressive && !aggressive) continue;

        // Clone the regex to avoid shared lastIndex state
        const re = new RegExp(pattern.regex.source, pattern.regex.flags);
        result = result.replace(re, match => {
            if (pattern.validate && !pattern.validate(match)) {
                return match; // false positive — leave it alone
            }
            hits[pattern.kind] = (hits[pattern.kind] ?? 0) + 1;
            return `[REDACTED:${pattern.kind}]`;
        });
    }

    return { redacted: result, hits };
}

// ── Self-check (for manual verification when vitest is not wired) ────
// TODO: tests once vitest is wired for electron/

if (typeof require !== 'undefined' && require.main === module) {
    const cases = [
        { input: 'key: sk-abc123def456ghi789jkl012mno', expect: 'API_KEY' },
        { input: 'token: ghp_1234567890abcdefABCD1234', expect: 'API_KEY' },
        { input: 'slack: xoxb-123-456-abc', expect: 'API_KEY' },
        { input: 'google: AIzaSyA1234567890abcdefghijklmnopqrst', expect: 'API_KEY' },
        { input: 'aws: AKIAIOSFODNN7EXAMPLE', expect: 'API_KEY' },
        { input: 'jwt: eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiIxMjM0NTY3ODkwIn0.abcDEF123456', expect: 'JWT' },
        { input: 'auth: Bearer eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9.payload.signature', expect: 'BEARER_TOKEN' },
        { input: 'card: 4111 1111 1111 1111', expect: 'CREDIT_CARD' },
        { input: 'ssn: 123-45-6789', expect: 'SSN' },
        { input: '-----BEGIN RSA PRIVATE KEY-----\nMIIE...\n-----END RSA PRIVATE KEY-----', expect: 'PRIVATE_KEY' },
        { input: 'password: "hunter2secret"', expect: 'PASSWORD' },
        // Negative cases
        { input: 'Hello world, nothing secret here', expect: null },
        { input: 'card: 1234567890', expect: null }, // too short, no Luhn
    ];

    let passed = 0;
    let failed = 0;
    for (const c of cases) {
        const isPasswordCase = c.expect === 'PASSWORD';
        const r = redactPII(c.input, { aggressive: isPasswordCase });
        const found = Object.keys(r.hits).length > 0;
        const ok = c.expect ? found && r.hits[c.expect] > 0 : !found;
        if (ok) {
            passed++;
        } else {
            failed++;
            console.error(`FAIL: "${c.input.slice(0, 40)}" — expected ${c.expect ?? 'no match'}, got hits=${JSON.stringify(r.hits)}`);
        }
    }
    console.log(`Self-check: ${passed} passed, ${failed} failed`);
    process.exit(failed > 0 ? 1 : 0);
}
