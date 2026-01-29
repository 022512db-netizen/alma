import { useState, useMemo, useEffect } from 'react';
import { cn } from '@/lib/utils';
import { useI18n } from '@/hooks';
import { ChevronUp, Circle, CheckCircle2, Loader2, X } from 'lucide-react';
import { motion, AnimatePresence } from 'framer-motion';
import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/ui/tooltip';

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
    isGenerating?: boolean;
    onClear?: () => void;
}

export function TodoListIndicator({ todos, className, isGenerating, onClear }: TodoListIndicatorProps) {
    const { t } = useI18n();

    const { completedCount, totalCount, currentTask, allCompleted } = useMemo(() => {
        const completed = todos.filter(todo => todo.status === 'completed').length;
        const inProgress = todos.find(todo => todo.status === 'in_progress');
        return {
            completedCount: completed,
            totalCount: todos.length,
            currentTask: inProgress,
            allCompleted: todos.length > 0 && completed === todos.length,
        };
    }, [todos]);

    // Default to collapsed when all tasks are completed
    const [isExpanded, setIsExpanded] = useState(!allCompleted);

    // Auto-collapse when all tasks completed, auto-expand when there are pending tasks
    useEffect(() => {
        setIsExpanded(!allCompleted);
    }, [allCompleted]);

    if (todos.length === 0) {
        return null;
    }

    const getStatusIcon = (status: TodoStatus) => {
        switch (status) {
            case 'completed':
                return <CheckCircle2 className="size-4 text-primary shrink-0" />;
            case 'in_progress':
                // Only show spinner when actively generating
                return isGenerating ? (
                    <Loader2 className="size-4 text-muted-foreground animate-spin shrink-0" />
                ) : (
                    <Circle className="size-4 text-muted-foreground/50 shrink-0" />
                );
            case 'pending':
            default:
                return <Circle className="size-4 text-muted-foreground/50 shrink-0" />;
        }
    };

    return (
        <div className={cn('rounded-lg border border-border/50 bg-muted/30 overflow-hidden', className)}>
            {/* Header - clickable to toggle */}
            <div className="flex items-center justify-between px-4 py-3">
                <button
                    type="button"
                    className="flex flex-1 items-center hover:bg-muted/50 transition-colors rounded -mx-2 px-2 py-1"
                    onClick={() => setIsExpanded(!isExpanded)}
                >
                    {!isExpanded && currentTask ? (
                        /* Collapsed with current task: show task name + progress */
                        <div className="flex items-center gap-2.5 text-sm min-w-0">
                            {isGenerating ? (
                                <Loader2 className="size-4 text-muted-foreground animate-spin shrink-0" />
                            ) : (
                                <Circle className="size-4 text-muted-foreground/50 shrink-0" />
                            )}
                            <span className="text-foreground truncate">{currentTask.activeForm || currentTask.content}</span>
                            <span className="text-muted-foreground shrink-0">
                                ({completedCount}/{totalCount})
                            </span>
                        </div>
                    ) : (
                        /* Expanded or no current task: show full progress */
                        <div className="flex items-center gap-2 text-sm font-medium text-foreground">
                            <ChevronUp className={cn('size-4 text-muted-foreground transition-transform duration-200', !isExpanded && 'rotate-180')} />
                            <span>{t('chat.todo.progress', { completed: completedCount, total: totalCount })}</span>
                        </div>
                    )}
                </button>
                {onClear && (
                    <Tooltip>
                        <TooltipTrigger asChild>
                            <button
                                type="button"
                                className="ml-2 p-1 rounded hover:bg-muted/50 transition-colors text-muted-foreground hover:text-foreground"
                                onClick={e => {
                                    e.stopPropagation();
                                    onClear();
                                }}
                            >
                                <X className="size-4" />
                            </button>
                        </TooltipTrigger>
                        <TooltipContent side="top">{t('chat.todo.clear')}</TooltipContent>
                    </Tooltip>
                )}
            </div>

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
