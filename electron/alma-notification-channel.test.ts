import { describe, expect, it } from 'vitest';
import { stripAlmaNotificationFromParts } from './alma-notification-channel';

describe('stripAlmaNotificationFromParts', () => {
    it('cleans the tag out of an AttemptCompletion result in place', () => {
        const part = {
            type: 'tool-AttemptCompletion',
            input: { result: 'Done.\n<alma_notification>Fixed the build</alma_notification>' },
            output: { result: 'Done.\n<alma_notification>Fixed the build</alma_notification>' },
        };
        const res = stripAlmaNotificationFromParts([part]);
        expect(res.notification).toBe('Fixed the build');
        expect(part.input.result).toBe('Done.');
        expect(part.output.result).toBe('Done.');
    });

    it('still cleans text parts', () => {
        const part = { type: 'text', text: 'Hi<alma_notification>Said hi</alma_notification>' };
        const res = stripAlmaNotificationFromParts([part]);
        expect(res.notification).toBe('Said hi');
        expect(res.parts?.[0].text).toBe('Hi');
    });
});
