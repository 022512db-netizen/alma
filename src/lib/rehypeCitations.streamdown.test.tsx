import { expect, it } from 'vitest';
import type { ComponentProps } from 'react';
import { renderToStaticMarkup } from 'react-dom/server';
import { Streamdown, defaultRehypePlugins } from 'streamdown';
import { CITATION_TAG, rehypeCitations } from './rehypeCitations';

type Props = ComponentProps<typeof Streamdown>;

it('Streamdown renders citation markers through the citation component, table cells with raw <br> included', () => {
    const rehypePlugins = [...Object.values(defaultRehypePlugins), [rehypeCitations, { indices: new Set([1]) }]] as Props['rehypePlugins'];
    const components = {
        [CITATION_TAG]: (p: { 'data-citation-index'?: string }) => <sup className="cite">C{p['data-citation-index']}</sup>,
    } as Props['components'];
    const html = renderToStaticMarkup(
        <Streamdown mode="static" rehypePlugins={rehypePlugins} components={components}>
            {'| a | b |\n|---|---|\n| x [1]<br>y | z |\n\nText [1] `[1]`'}
        </Streamdown>
    );
    expect(html.match(/class="cite">C1/g)).toHaveLength(2);
});
