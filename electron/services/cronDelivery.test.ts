import { describe, expect, it, vi } from 'vitest';
import { deliveryChunks, deliverTelegramCronResult } from './cronDelivery';

describe('cron channel delivery receipts', () => {
    it('splits long results losslessly, including emoji on a chunk boundary', () => {
        const text = 'a'.repeat(3999) + '😀' + '中文'.repeat(4000);
        const chunks = [...deliveryChunks(text, 4000)];
        expect(chunks.join('')).toBe(text);
        expect(chunks.every(chunk => chunk.length <= 4000)).toBe(true);
        expect(chunks[0]).toHaveLength(3999);
        expect(chunks[1].startsWith('😀')).toBe(true);
        expect(() => [...deliveryChunks(text, 0)]).toThrow();
    });

    it('requires an acknowledged receipt for every chunk and sends the exact target', async () => {
        const text = 'x'.repeat(3999) + '😀' + '尾部'.repeat(2200);
        const fetcher = vi.fn<typeof fetch>(async () => Response.json({ ok: true, result: { message_id: 123 } }));
        await deliverTelegramCronResult('fixture-token', '-123', text, fetcher);
        const payloads = fetcher.mock.calls.map(([, options]) => JSON.parse(String(options?.body)));
        expect(payloads.map(body => body.text).join('')).toBe(text);
        expect(payloads.every(body => body.chat_id === '-123')).toBe(true);
        expect(fetcher.mock.calls.every(([, options]) => options?.signal instanceof AbortSignal)).toBe(true);
    });

    it.each([
        new Response('Forbidden', { status: 403 }),
        Response.json({ ok: false, description: 'rejected' }),
        Response.json({ ok: true }),
        Response.json({ ok: true, result: { message_id: '123' } }),
        Response.json({ ok: true, result: { message_id: 0 } }),
        new Response('not JSON'),
    ])('does not report success for HTTP, API or malformed receipts (%#)', async response => {
        const fetcher = vi.fn<typeof fetch>(async () => response.clone());
        await expect(deliverTelegramCronResult('fixture-token', '123', 'Reminder', fetcher)).rejects.toThrow();
        expect(fetcher).toHaveBeenCalledOnce();
    });

    it('rejects a failed later chunk instead of pretending the full result was delivered', async () => {
        const fetcher = vi
            .fn<typeof fetch>()
            .mockResolvedValueOnce(Response.json({ ok: true, result: { message_id: 1 } }))
            .mockResolvedValueOnce(Response.json({ ok: false }));
        await expect(deliverTelegramCronResult('fixture-token', '123', 'x'.repeat(9000), fetcher)).rejects.toThrow();
        expect(fetcher).toHaveBeenCalledTimes(2);
    });

    it('propagates network rejection to the run history', async () => {
        const fetcher = vi.fn<typeof fetch>().mockRejectedValue(new Error('offline'));
        await expect(deliverTelegramCronResult('fixture-token', '123', 'Reminder', fetcher)).rejects.toThrow('offline');
    });
});
