import type { ReactNode } from 'react';
import { usePlatformContext } from '@/contexts/usePlatformContext';

interface NativeFeatureGateProps {
    /** Feature key. Components that depend on capabilities iOS lacks pass their key here. */
    feature:
        | 'terminal'
        | 'computer-use'
        | 'pip'
        | 'global-shortcut'
        | 'whisper-local'
        | 'mcp-stdio-local'
        | 'git-service'
        | 'snapshot'
        | 'file-watcher'
        | 'skyshot'
        | 'multi-window';
    children: ReactNode;
    fallback?: ReactNode;
}

const IOS_UNSUPPORTED: ReadonlySet<NativeFeatureGateProps['feature']> = new Set([
    'terminal',
    'computer-use',
    'pip',
    'global-shortcut',
    'whisper-local',
    'mcp-stdio-local',
    'git-service',
    'file-watcher',
    'skyshot',
    'multi-window',
]);

/**
 * Hides children on platforms that cannot support the feature. Used so iOS
 * does not render entry points whose underlying bridge is a no-op.
 */
export function NativeFeatureGate({ feature, children, fallback = null }: NativeFeatureGateProps) {
    const { isIOS } = usePlatformContext();
    if (isIOS && IOS_UNSUPPORTED.has(feature)) {
        return <>{fallback}</>;
    }
    return <>{children}</>;
}
