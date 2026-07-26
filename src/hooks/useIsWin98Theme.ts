import { useEffect, useState } from 'react';

/**
 * True while the active base46 theme is "win98" (theme-utils mirrors the
 * active theme name onto <html data-base46-theme>). Attribute-driven so it
 * works identically in every window without threading theme context around.
 */
export function useIsWin98Theme(): boolean {
    const [active, setActive] = useState(() => document.documentElement.getAttribute('data-base46-theme') === 'win98');

    useEffect(() => {
        const root = document.documentElement;
        const observer = new MutationObserver(() => {
            setActive(root.getAttribute('data-base46-theme') === 'win98');
        });
        observer.observe(root, { attributes: true, attributeFilter: ['data-base46-theme'] });
        return () => observer.disconnect();
    }, []);

    return active;
}
