import { Ungroup } from 'lucide-react';
import { cn } from '@/lib/utils';
import { useI18n } from '@/hooks';
import { leavesOf } from '@/lib/chatSplit';
import { getChatSplitTreeStore, removePane } from '@/lib/chatSplitTrees';
import { useChatSplitTree } from '@/hooks/useChatSplitTrees';
import { ThreadDeleteButton } from './ThreadDeleteButton';

interface ThreadRowEndButtonProps {
    threadId: string;
    onDelete: () => void;
    className?: string;
    iconSize?: number;
}

/**
 * The hover button at the end of a sidebar thread row. A thread that opens
 * in a split gets "ungroup" there — it leaves its group (a group of two
 * dissolves) and the thread itself stays; deleting it is still in the context
 * menu. Any other thread gets the usual delete-with-confirm.
 */
export function ThreadRowEndButton({ threadId, onDelete, className, iconSize = 14 }: ThreadRowEndButtonProps) {
    const { t } = useI18n();
    const tree = useChatSplitTree(threadId);
    if (!tree) return <ThreadDeleteButton className={className} iconSize={iconSize} onDelete={onDelete} />;
    const label = leavesOf(tree).length > 2 ? t('chat.splitPane.leaveGroup') : t('chat.splitPane.ungroup');
    return (
        <button
            type="button"
            data-testid="thread-split-ungroup"
            style={{ height: iconSize + 8 }}
            className={cn(
                'absolute top-1/2 -translate-y-1/2 flex items-center justify-center cursor-pointer rounded-md px-1 text-muted-foreground/40 opacity-0 transition-[opacity,color] duration-200 hover:text-foreground/75 group-hover:opacity-100',
                className
            )}
            onClick={e => {
                e.stopPropagation();
                const store = getChatSplitTreeStore();
                store.set(removePane(store.get(), threadId));
            }}
            title={label}
            aria-label={label}
        >
            <Ungroup size={iconSize} strokeWidth={1.75} />
        </button>
    );
}
