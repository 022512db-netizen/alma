/**
 * The Responses API takes an assistant message in `input` without a `type`,
 * and @ai-sdk/openai leaves it out. A gateway that reads `input` by each
 * item's type refuses the second turn of a chat with 400 (Command Code's
 * DeepSeek; Discord: jsknine). OpenAI's own schema names the item
 * `"type": "message"`, so every Responses request says so, as the Go server's
 * does (server-go/ai/openai/responses_input.go).
 */
export function withResponsesMessageType(fetchImpl: typeof fetch): typeof fetch {
    return async (input, init) => {
        const body = init?.body;
        if (typeof body !== 'string' || !body.includes('"input":[') || !body.includes('"role":"assistant"')) return fetchImpl(input, init);
        let request: { input?: unknown };
        try {
            request = JSON.parse(body);
        } catch {
            return fetchImpl(input, init);
        }
        if (!Array.isArray(request?.input)) return fetchImpl(input, init);
        const items = request.input.map(item => (item?.role === 'assistant' && item.type === undefined ? { type: 'message', ...item } : item));
        return fetchImpl(input, { ...init, body: JSON.stringify({ ...request, input: items }) });
    };
}
