import { describe, expect, it } from 'vitest';
import { LIBREOFFICE_VERSION, PRESENTATION_RENDERER_ARTIFACTS, presentationRendererArtifact } from './rendererArtifacts';

describe('presentation renderer release artifacts', () => {
    it('pins a checksum and packaged executable path for every release target', () => {
        expect(PRESENTATION_RENDERER_ARTIFACTS).toHaveLength(4);
        for (const artifact of PRESENTATION_RENDERER_ARTIFACTS) {
            expect(artifact.url).toContain(`/stable/${LIBREOFFICE_VERSION}/`);
            expect(artifact.sha256).toMatch(/^[a-f0-9]{64}$/);
            expect(artifact.executablePath).toMatch(/soffice(?:\.exe)?$/);
        }
    });

    it('rejects unsupported platforms instead of shipping without a renderer', () => {
        expect(() => presentationRendererArtifact('freebsd', 'x64')).toThrow('No presentation renderer is available for freebsd-x64');
    });
});
