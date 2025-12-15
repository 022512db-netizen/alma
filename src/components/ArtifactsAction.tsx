import { Sparkles } from 'lucide-react';

import { Action } from '@/components/ai-elements/actions';
import { useI18n } from '@/hooks';
import { cn } from '@/lib/utils';

type ArtifactsActionProps = {
    value: boolean;
    onChange: (value: boolean) => void;
    disabled?: boolean;
};

export function ArtifactsAction({ value, onChange, disabled }: ArtifactsActionProps) {
    const { t } = useI18n();

    const tooltip = value ? t('chat.artifacts.enabled') : t('chat.artifacts.disabled');

    return (
        <Action
            tooltip={tooltip}
            label={t('chat.artifacts.button')}
            disabled={disabled}
            onClick={() => onChange(!value)}
            className={cn(value ? 'bg-primary/10 text-primary hover:text-primary focus-visible:text-primary' : 'text-muted-foreground')}
        >
            <Sparkles className="size-4" />
        </Action>
    );
}
