import { usePromptAppsContext } from '@/contexts/PromptAppsContext';
import { PromptAppsManager } from './PromptAppsManager';

export function PromptAppsModals() {
    const { isManagerOpen, closeManager } = usePromptAppsContext();

    return <PromptAppsManager open={isManagerOpen} onOpenChange={open => !open && closeManager()} />;
}
