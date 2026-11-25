// Generates server-go/internal/turns/testdata/surrogate_cut_fixture.json:
// Node's .slice cuts that land inside a surrogate pair (toPublicGenerationError's
// responseBody, the retry classify's errorType), which Go's
// TestSurrogateCutMatchesNode replays. To regenerate, from the repo root:
// `npx -y tsx@4 server-go/internal/turns/testdata/surrogate_cut_fixture.gen.ts > server-go/internal/turns/testdata/surrogate_cut_fixture.json`
import { toPublicGenerationError } from '../../../../electron/generation-error';
const err = (message: string, extra: Record<string, unknown>) => Object.assign(new Error(message), extra);
const bodies: Record<string, string> = {
    midPair: 'x'.repeat(1999) + '\u{1F600}tail',
    afterPair: 'x'.repeat(1998) + '\u{1F600}tail',
    redactedMidPair: '{"api_key":"sk-0123456789"} ' + 'x'.repeat(1999 - '{"api_key":"[REDACTED]"} '.length) + '\u{1F680}!',
};
const out: Record<string, unknown> = {};
for (const [k, body] of Object.entries(bodies)) {
    out['details.' + k] = { body, details: JSON.stringify(toPublicGenerationError(err('Bad Gateway', { statusCode: 502, responseBody: body }))) };
}
for (const [k, msg] of Object.entries({ midPair: 'y'.repeat(79) + '\u{1F600}z', afterPair: 'y'.repeat(78) + '\u{1F600}z' })) {
    out['errorType.' + k] = { message: msg, errorType: JSON.stringify('retryable error (' + msg.slice(0, 80) + ')') };
}
console.log(JSON.stringify(out, null, 1));
