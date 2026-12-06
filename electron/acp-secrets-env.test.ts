import { describe, expect, it } from 'vitest';
import { acpSecretsStamp, redactAcpToolOutput } from './acp-session-manager';

describe('ACP injected secrets', () => {
    it('stamps the same secrets the same way, whatever their order', () => {
        expect(acpSecretsStamp({})).toBe('');
        expect(acpSecretsStamp({ A_KEY: 'one', B_KEY: 'two' })).toBe(acpSecretsStamp({ B_KEY: 'two', A_KEY: 'one' }));
    });

    it('changes the stamp when a secret is added, removed or given a new value', () => {
        const base = acpSecretsStamp({ GH_TOKEN: 'old-value' });
        expect(acpSecretsStamp({ GH_TOKEN: 'new-value' })).not.toBe(base);
        expect(acpSecretsStamp({ GH_TOKEN: 'old-value', NPM_TOKEN: 'x' })).not.toBe(base);
        expect(acpSecretsStamp({})).not.toBe(base);
    });

    it('redacts secret values from string and structured tool output', () => {
        const redact = (t: string) => t.split('s3cr3t-value').join('[REDACTED:GH_TOKEN]');
        expect(redactAcpToolOutput('token=s3cr3t-value', redact)).toBe('token=[REDACTED:GH_TOKEN]');
        expect(redactAcpToolOutput([{ type: 'content', content: { type: 'text', text: 'echo s3cr3t-value' } }], redact)).toEqual([
            { type: 'content', content: { type: 'text', text: 'echo [REDACTED:GH_TOKEN]' } },
        ]);
        const untouched = { stdout: 'nothing here' };
        expect(redactAcpToolOutput(untouched, redact)).toBe(untouched);
        expect(redactAcpToolOutput(null, redact)).toBeNull();
    });
});
