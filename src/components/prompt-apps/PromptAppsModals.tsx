import { usePromptAppsContext } from '@/contexts/PromptAppsContext';
import { PromptAppsManager } from './PromptAppsManager';
import { PromptAppRunner } from './PromptAppRunner';

export function PromptAppsModals() {
    const { isManagerOpen, closeManager, runningApp, closeRunner } = usePromptAppsContext();

    return (
        <>
            <PromptAppsManager open={isManagerOpen} onOpenChange={open => !open && closeManager()} />
            {runningApp && <PromptAppRunner open={!!runningApp} onOpenChange={() => closeRunner()} promptApp={runningApp} />}
        </>
    );
}
