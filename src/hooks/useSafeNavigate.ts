import { useContext } from 'react';
import { useNavigate, UNSAFE_NavigationContext } from 'react-router-dom';

/**
 * Safe navigate hook that returns null if not in router context.
 * Useful for components that may be used both inside and outside of a Router.
 */
export function useSafeNavigate() {
    const navContext = useContext(UNSAFE_NavigationContext);
    // Only call useNavigate if we're in a router context
    // eslint-disable-next-line react-hooks/rules-of-hooks
    return navContext?.navigator ? useNavigate() : null;
}
