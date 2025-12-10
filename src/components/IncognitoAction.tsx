import { Eye, EyeOff } from 'lucide-react';

import { Action } from '@/components/ai-elements/actions';
import { useI18n } from '@/hooks';
import { cn } from '@/lib/utils';

type IncognitoActionProps = {
    value: boolean;
    onChange: (value: boolean) => void;
    disabled?: boolean;
};

export function IncognitoAction({ value, onChange, disabled }: IncognitoActionProps) {
    const { t } = useI18n();

    const tooltip = value ? t('chat.incognito.enabled') : t('chat.incognito.disabled');

    return (
        <Action
            tooltip={tooltip}
            label={t('chat.incognito.button')}
            disabled={disabled}
            onClick={() => onChange(!value)}
            className={cn(value ? 'bg-primary/10 text-primary hover:text-primary focus-visible:text-primary' : 'text-muted-foreground')}
        >
            {value ? <EyeOff className="size-4" /> : <Eye className="size-4" />}
        </Action>
    );
}
