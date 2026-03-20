export function isTaskInterruptedByAppRestart(partState?: string, errorText?: string | null, taskError?: string | null): boolean {
    return (partState === 'output-error' && errorText === 'Interrupted (app restarted)') || taskError === 'Process terminated on app restart';
}
