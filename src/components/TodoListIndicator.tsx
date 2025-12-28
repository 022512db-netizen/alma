import { useState, useMemo } from 'react';
import { cn } from '@/lib/utils';
import { useI18n } from '@/hooks';
import { ChevronUp, Circle, CheckCircle2, Loader2 } from 'lucide-react';
import { motion, AnimatePresence } from 'framer-motion';

export type TodoStatus = 'pending' | 'in_progress' | 'completed';

export type TodoItem = {
    content: string;
    activeForm?: string;
    status: TodoStatus;
    updatedAt: string;
};

interface TodoListIndicatorProps {
    todos: TodoItem[];
    className?: string;
}

export function TodoListIndicator({ todos, className }: TodoListIndicatorProps) {
    const { t } = useI18n();
    const [isExpanded, setIsExpanded] = useState(true);

    const { completedCount, totalCount } = useMemo(() => {
        const completed = todos.filter(todo => todo.status === 'completed').length;
        return { completedCount: completed, totalCount: todos.length };
    }, [todos]);

    if (todos.length === 0) {
        return null;
    }

    const getStatusIcon = (status: TodoStatus) => {
        switch (status) {
            case 'completed':
                return <CheckCircle2 className="size-4 text-primary shrink-0" />;
            case 'in_progress':
                return <Loader2 className="size-4 text-muted-foreground animate-spin shrink-0" />;
            case 'pending':
            default:
                return <Circle className="size-4 text-muted-foreground/50 shrink-0" />;
        }
    };

    return (
        <div className={cn('rounded-lg border border-border/50 bg-muted/30 overflow-hidden', className)}>
            {/* Header - clickable to toggle */}
            <button
                type="button"
                className="flex w-full items-center justify-between px-4 py-3 hover:bg-muted/50 transition-colors"
                onClick={() => setIsExpanded(!isExpanded)}
            >
                <div className="flex items-center gap-2 text-sm font-medium text-foreground">
                    <ChevronUp className={cn('size-4 text-muted-foreground transition-transform duration-200', !isExpanded && 'rotate-180')} />
                    <span>{t('chat.todo.progress', { completed: completedCount, total: totalCount })}</span>
                </div>
            </button>

            {/* Task list - collapsible */}
            <AnimatePresence initial={false}>
                {isExpanded && (
                    <motion.div
                        initial={{ height: 0, opacity: 0 }}
                        animate={{ height: 'auto', opacity: 1 }}
                        exit={{ height: 0, opacity: 0 }}
                        transition={{ duration: 0.2, ease: [0.33, 1, 0.68, 1] }}
                        className="overflow-hidden"
                    >
                        <div className="px-4 pb-3 space-y-2">
                            {todos.map((todo, index) => (
                                <div key={`${todo.content}-${index}`} className="flex items-start gap-2">
                                    {getStatusIcon(todo.status)}
                                    <span
                                        className={cn(
                                            'text-sm leading-tight',
                                            todo.status === 'completed' && 'text-muted-foreground line-through',
                                            todo.status === 'in_progress' && 'text-foreground',
                                            todo.status === 'pending' && 'text-muted-foreground'
                                        )}
                                    >
                                        {todo.status === 'in_progress' && todo.activeForm ? todo.activeForm : todo.content}
                                    </span>
                                </div>
                            ))}
                        </div>
                    </motion.div>
                )}
            </AnimatePresence>
        </div>
    );
}
