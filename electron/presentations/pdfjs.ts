/**
 * pdfjs-dist under Node parses in this thread, loading its parser with
 * import('./pdf.worker.mjs') relative to the module that holds pdf.mjs —
 * unless globalThis.pdfjsWorker is set. Bundled into alma-server's
 * presentationRenderer / presentationMaterialExtractor worker files there is
 * no pdf.worker.mjs beside the bundle ("Setting up fake worker failed:
 * Cannot find module …/lib/pdf.worker.mjs"), so load the parser first: it
 * sets globalThis.pdfjsWorker, and the bundle carries it.
 */
export async function loadPdfjs(): Promise<typeof import('pdfjs-dist/legacy/build/pdf.mjs')> {
    await import('pdfjs-dist/legacy/build/pdf.worker.mjs');
    return import('pdfjs-dist/legacy/build/pdf.mjs');
}
