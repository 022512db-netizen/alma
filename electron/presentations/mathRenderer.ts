import { mathjax } from '@mathjax/src/js/mathjax.js';
import { TeX } from '@mathjax/src/js/input/tex.js';
import { SVG } from '@mathjax/src/js/output/svg.js';
import { liteAdaptor } from '@mathjax/src/js/adaptors/liteAdaptor.js';
import { RegisterHTMLHandler } from '@mathjax/src/js/handlers/html.js';

const adaptor = liteAdaptor();
RegisterHTMLHandler(adaptor);
const document = mathjax.document('', {
    InputJax: new TeX(),
    OutputJax: new SVG({ fontCache: 'none' }),
});

export function renderPresentationMathSvg(latex: string, color: string, display: boolean): string {
    const converted = document.convert(latex, { display });
    const container = adaptor.outerHTML(converted);
    const svg = container.match(/<svg\b[\s\S]*<\/svg>/i)?.[0];
    if (!svg) throw new Error('MathJax did not produce SVG output');
    return svg.replace(/currentColor/g, `#${color}`).replace(/<svg\b/, `<svg data-latex="${escapeXml(latex)}"`);
}

function escapeXml(value: string): string {
    return value.replace(/&/g, '&amp;').replace(/"/g, '&quot;').replace(/</g, '&lt;').replace(/>/g, '&gt;');
}
