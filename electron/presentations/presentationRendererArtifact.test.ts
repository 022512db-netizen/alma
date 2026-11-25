import { describe, expect, it } from 'vitest';
import { LIBREOFFICE_BUILD, LIBREOFFICE_VERSION, PRESENTATION_RENDERER_ARTIFACTS, presentationRendererArtifact } from './rendererArtifacts';

describe('presentation renderer release artifacts', () => {
    it('pins a checksum and packaged executable path for every release target', () => {
        expect(PRESENTATION_RENDERER_ARTIFACTS).toHaveLength(4);
        for (const artifact of PRESENTATION_RENDERER_ARTIFACTS) {
            // The mirrored /stable/ copy first, then the archive copy, which
            // outlives /stable/ (26.2.6 404'd there once 26.2.7 shipped).
            expect(artifact.urls).toHaveLength(2);
            expect(artifact.urls[0]).toContain(`/libreoffice/stable/${LIBREOFFICE_VERSION}/`);
            expect(artifact.urls[0]).toContain(`LibreOffice_${LIBREOFFICE_VERSION}_`);
            expect(artifact.urls[1]).toContain(`downloadarchive.documentfoundation.org/libreoffice/old/${LIBREOFFICE_BUILD}/`);
            expect(artifact.urls[1]).toContain(`LibreOffice_${LIBREOFFICE_BUILD}_`);
            expect(artifact.sha256).toMatch(/^[a-f0-9]{64}$/);
            expect(artifact.executablePath).toMatch(/soffice(?:\.exe)?$/);
        }
    });

    it('names the build that became the release', () => {
        expect(LIBREOFFICE_BUILD.startsWith(`${LIBREOFFICE_VERSION}.`)).toBe(true);
    });

    it('rejects unsupported platforms instead of shipping without a renderer', () => {
        expect(() => presentationRendererArtifact('freebsd', 'x64')).toThrow('No presentation renderer is available for freebsd-x64');
    });
});
