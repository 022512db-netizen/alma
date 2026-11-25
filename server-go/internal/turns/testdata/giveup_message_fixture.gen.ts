// Generates server-go/internal/turns/testdata/giveup_message_fixture.json:
// the retry give-up's generation_error (electron/server.ts goRetryHost
// giveUp: the "Generation failed after N retries" text and its details) for
// errors whose details.message is not a provider's (no data, body or direct
// provider payload): the error's own message, a chained one, the fallback.
// Go's TestGiveUpMessageMatchesNode replays each input as a TurnError. To
// regenerate, from the repo root:
// `npx -y tsx@4 server-go/internal/turns/testdata/giveup_message_fixture.gen.ts > server-go/internal/turns/testdata/giveup_message_fixture.json`
import { toPublicGenerationError } from '../../../../electron/generation-error';

type Wire = { message: string; [k: string]: unknown };
// The error as the AI SDK hands it over: an Error carrying the wire fields,
// its chain Errors too.
const toError = (w: Wire): Error => {
    const { message, lastError, originalError, cause, ...rest } = w;
    const e = Object.assign(new Error(message), rest) as Error & Record<string, unknown>;
    if (lastError) e.lastError = toError(lastError as Wire);
    if (originalError) e.originalError = toError(originalError as Wire);
    if (cause) e.cause = toError(cause as Wire);
    return e;
};
const inputs: Record<string, Wire> = {
    plain: { message: 'connect ECONNREFUSED 127.0.0.1:443', statusCode: 503 },
    retryable: { message: 'Service Unavailable', statusCode: 503, isRetryable: true },
    htmlBody: { message: 'Bad Gateway', statusCode: 502, responseBody: '<html><body>502 Bad Gateway</body></html>' },
    retryError: {
        message: 'Failed after 3 attempts. Last error: Too Many Requests',
        lastError: { message: 'Too Many Requests', statusCode: 429, isRetryable: true },
    },
    causeChain: { message: 'fetch failed', cause: { message: 'getaddrinfo ENOTFOUND api.example.invalid' } },
    originalError: { message: 'wrapped by the retry', originalError: { message: 'socket hang up', statusCode: 500 } },
    emptyMessage: { message: '', statusCode: 500 },
    secret: { message: 'Unauthorized: key sk-abcdefghijklmnopqrstuvwxyz0123 rejected', statusCode: 401 },
};
const streak = 3;
const out: Record<string, unknown> = {};
for (const [k, w] of Object.entries(inputs)) {
    const error: any = toError(w);
    const message = error instanceof Error ? error.message : String(error);
    out[k] = {
        input: w,
        error: `Generation failed after ${streak} retries: ${message}`,
        details: JSON.stringify(toPublicGenerationError(error.originalError ?? error)),
    };
}
console.log(JSON.stringify(out, null, 1));
