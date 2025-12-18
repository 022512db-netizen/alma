import { memo, useCallback } from 'react';
import { Blocks } from 'lucide-react';

import { Action } from '@/components/ai-elements/actions';
import { useI18n } from '@/hooks';
import { cn } from '@/lib/utils';

type ArtifactsActionProps = {
    value: boolean;
    onChange: (value: boolean) => void;
    disabled?: boolean;
};

export const ArtifactsAction = memo(function ArtifactsAction({ value, onChange, disabled }: ArtifactsActionProps) {
    const { t } = useI18n();

    const tooltip = value ? t('chat.artifacts.enabled') : t('chat.artifacts.disabled');

    const handleClick = useCallback(() => {
        onChange(!value);
    }, [onChange, value]);

    return (
        <Action
            tooltip={tooltip}
            label={t('chat.artifacts.button')}
            disabled={disabled}
            onClick={handleClick}
            className={cn(value ? 'bg-primary/10 text-primary hover:text-primary focus-visible:text-primary' : 'text-muted-foreground')}
        >
            <Blocks className="size-4" />
        </Action>
    );
});
