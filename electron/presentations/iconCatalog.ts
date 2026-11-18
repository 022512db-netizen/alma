import { icons as lucideIcons } from '@iconify-json/lucide';
import { getIconData, iconToSVG } from '@iconify/utils';

export interface PresentationIconResult {
    name: string;
    keywords: string[];
}

const iconNames = Object.keys(lucideIcons.icons).sort();

function tokens(value: string): string[] {
    return value
        .toLowerCase()
        .split(/[^a-z0-9]+/)
        .filter(Boolean);
}

let codeUnitOrder: boolean | undefined;

/**
 * Whether this process's localeCompare (findPresentationIcons' tie-break)
 * orders the icon names as their code units do. The Go turn's copy
 * (native_presentation.go) sorts by code units, so it only takes the tool
 * when this holds (it can fail under a tailored locale, e.g. Danish "aa").
 */
export function presentationIconOrderIsCodeUnitOrder(): boolean {
    codeUnitOrder ??= iconNames.every((name, i) => i === 0 || iconNames[i - 1].localeCompare(name) < 0);
    return codeUnitOrder;
}

export function findPresentationIcons(query: string, limit = 24): PresentationIconResult[] {
    const queryTokens = tokens(query);
    return iconNames
        .map(name => {
            const nameTokens = tokens(name);
            const score = queryTokens.length
                ? queryTokens.reduce((total, token) => {
                      if (name === token) return total + 100;
                      if (name.startsWith(token)) return total + 40;
                      if (nameTokens.includes(token)) return total + 24;
                      if (name.includes(token)) return total + 10;
                      return total;
                  }, 0)
                : 1;
            return { name, keywords: nameTokens, score };
        })
        .filter(result => result.score > 0)
        .sort((left, right) => right.score - left.score || left.name.localeCompare(right.name))
        .slice(0, limit)
        .map(({ name, keywords }) => ({ name, keywords }));
}

export function renderPresentationIconSvg(name: string, color: string, strokeWidth = 2): string {
    const icon = getIconData(lucideIcons, name);
    if (!icon) throw new Error(`Unknown presentation icon: ${name}. Use PresentationListIcons to find a valid icon name.`);
    const rendered = iconToSVG(icon, { height: 'auto' });
    const body = rendered.body.replace(/currentColor/g, `#${color}`).replace(/stroke-width="[^"]+"/g, `stroke-width="${strokeWidth}"`);
    return `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 ${rendered.attributes.width} ${rendered.attributes.height}" data-icon-name="${name}">${body}</svg>`;
}
