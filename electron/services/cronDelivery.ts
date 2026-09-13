/** Split at UTF-16 limits without corrupting a surrogate pair across messages. */
export function* deliveryChunks(text: string, limit: number): Generator<string> {
    if (!Number.isInteger(limit) || limit < 2) throw new Error('Invalid delivery chunk limit');
    for (let offset = 0; offset < text.length; ) {
        let end = Math.min(offset + limit, text.length);
        const last = text.charCodeAt(end - 1);
        if (end < text.length && last >= 0xd800 && last <= 0xdbff) end--;
        yield text.slice(offset, end);
        offset = end;
    }
}

/** No swallowed HTTP/API failures: a run succeeds only after actual channel acknowledgement. */
export async function deliverTelegramCronResult(botToken: string, chatId: string, text: string, fetcher: typeof fetch = fetch): Promise<void> {
    for (const chunk of deliveryChunks(text, 4000)) {
        const response = await fetcher(`https://api.telegram.org/bot${botToken}/sendMessage`, {
            method: 'POST',
            headers: { 'Content-Type': 'application/json' },
            body: JSON.stringify({ chat_id: chatId, text: chunk }),
            signal: AbortSignal.timeout(10_000),
        });
        if (!response.ok) throw new Error(`Telegram delivery HTTP ${response.status}`);
        const receipt: unknown = await response.json();
        if (!receipt || typeof receipt !== 'object' || !('ok' in receipt) || receipt.ok !== true || !('result' in receipt)) {
            throw new Error('Telegram did not acknowledge message delivery');
        }
        const result = receipt.result;
        if (
            !result ||
            typeof result !== 'object' ||
            !('message_id' in result) ||
            typeof result.message_id !== 'number' ||
            !Number.isSafeInteger(result.message_id) ||
            result.message_id <= 0
        ) {
            throw new Error('Telegram delivery has no valid message receipt');
        }
    }
}
