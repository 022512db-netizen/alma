import { useState, useEffect, useCallback, useRef, useMemo } from 'react';
import { cn } from '@/lib/utils';
import { Wand2, Sparkles, Check, ArrowRight, X } from 'lucide-react';
import { motion, AnimatePresence } from 'framer-motion';
import type { SkillExtractionStage, ExtractedSkillInfo } from '@/types/chat';
import { useI18n } from '@/hooks';

const STAGE_PROGRESS: Record<string, number> = {
    analyzing: 0.3,
    extracting: 0.75,
    saving: 0.92,
    done: 1,
};

// Tiny dots that scatter from the icon center on completion
function ScatterDots() {
    const dots = useMemo(
        () =>
            Array.from({ length: 6 }, (_, i) => ({
                id: i,
                angle: (i / 6) * 360 + Math.random() * 30,
                distance: 12 + Math.random() * 10,
                delay: Math.random() * 0.1,
            })),
        []
    );

    return (
        <div className="absolute inset-0 pointer-events-none overflow-visible">
            {dots.map(d => {
                const rad = (d.angle * Math.PI) / 180;
                return (
                    <motion.div
                        key={d.id}
                        className="absolute size-1 rounded-full bg-foreground/25"
                        style={{ left: '50%', top: '50%', marginLeft: -2, marginTop: -2 }}
                        initial={{ opacity: 0.6, x: 0, y: 0, scale: 1 }}
                        animate={{
                            opacity: 0,
                            x: Math.cos(rad) * d.distance,
                            y: Math.sin(rad) * d.distance,
                            scale: 0,
                        }}
                        transition={{ duration: 0.5, delay: d.delay, ease: 'easeOut' }}
                    />
                );
            })}
        </div>
    );
}

function useTypewriter(text: string, enabled: boolean, speed = 35): string {
    const [displayed, setDisplayed] = useState('');
    const hasTypedRef = useRef(false);

    useEffect(() => {
        if (!enabled || hasTypedRef.current) {
            if (hasTypedRef.current) setDisplayed(text);
            return;
        }
        hasTypedRef.current = true;
        setDisplayed('');
        let i = 0;
        const timer = setInterval(() => {
            i++;
            setDisplayed(text.slice(0, i));
            if (i >= text.length) clearInterval(timer);
        }, speed);
        return () => clearInterval(timer);
    }, [text, enabled, speed]);

    return enabled ? displayed : text;
}

interface SkillExtractionCardProps {
    stage: SkillExtractionStage;
    message: string;
    extractedSkill?: ExtractedSkillInfo;
    onViewSkill?: (skillId: string) => void;
    onDismiss?: () => void;
    className?: string;
}

export function SkillExtractionCard({ stage, message, extractedSkill, onViewSkill, onDismiss, className }: SkillExtractionCardProps) {
    const { t } = useI18n();
    const [dismissed, setDismissed] = useState(false);
    const [showDots, setShowDots] = useState(false);
    const prevStageRef = useRef<SkillExtractionStage | null>(null);

    useEffect(() => {
        if (stage === 'done' && prevStageRef.current && prevStageRef.current !== 'done') {
            setShowDots(true);
            const timer = setTimeout(() => setShowDots(false), 700);
            return () => clearTimeout(timer);
        }
        prevStageRef.current = stage;
    }, [stage]);

    const handleDismiss = useCallback(() => {
        setDismissed(true);
        onDismiss?.();
    }, [onDismiss]);

    const typedName = useTypewriter(extractedSkill?.name || '', stage === 'done');

    if (stage === 'skipped' || dismissed) return null;

    const isDone = stage === 'done';
    const isActive = stage === 'analyzing' || stage === 'extracting' || stage === 'saving';
    const progress = STAGE_PROGRESS[stage] ?? 0;

    return (
        <AnimatePresence>
            <motion.div
                initial={{ opacity: 0, y: 6, height: 0 }}
                animate={{ opacity: 1, y: 0, height: 'auto' }}
                exit={{ opacity: 0, height: 0 }}
                transition={{ duration: 0.35, ease: [0.22, 1, 0.36, 1] }}
                className={cn('overflow-hidden', className)}
            >
                <div
                    className={cn(
                        'relative rounded-lg border px-3.5 py-3 transition-colors duration-500',
                        isDone ? 'border-border bg-muted/30' : 'border-border/60 bg-muted/15'
                    )}
                >
                    {/* Dismiss */}
                    <AnimatePresence>
                        {isDone && (
                            <motion.button
                                initial={{ opacity: 0 }}
                                animate={{ opacity: 1 }}
                                exit={{ opacity: 0 }}
                                transition={{ delay: 0.4 }}
                                onClick={handleDismiss}
                                className="absolute top-2 right-2 p-1 rounded text-muted-foreground/30 hover:text-muted-foreground transition-colors"
                            >
                                <X className="size-3" />
                            </motion.button>
                        )}
                    </AnimatePresence>

                    <div className="flex items-start gap-2.5">
                        {/* Icon */}
                        <div className="relative shrink-0 mt-px">
                            <motion.div
                                className="flex items-center justify-center size-7 rounded-md"
                                animate={{
                                    backgroundColor: isDone ? 'var(--color-foreground)' : 'var(--color-muted)',
                                    color: isDone ? 'var(--color-background)' : 'var(--color-muted-foreground)',
                                }}
                                transition={{ duration: 0.4, ease: 'easeOut' }}
                            >
                                <AnimatePresence mode="wait">
                                    {isDone ? (
                                        <motion.div
                                            key="check"
                                            initial={{ scale: 0, rotate: -45 }}
                                            animate={{ scale: 1, rotate: 0 }}
                                            transition={{ type: 'spring', stiffness: 350, damping: 18, delay: 0.1 }}
                                        >
                                            <Check className="size-3.5" strokeWidth={2.5} />
                                        </motion.div>
                                    ) : (
                                        <motion.div
                                            key="wand"
                                            animate={{ rotate: isActive ? [0, -6, 6, -3, 3, 0] : 0 }}
                                            transition={{ duration: 2.5, repeat: isActive ? Infinity : 0, ease: 'easeInOut' }}
                                        >
                                            <Wand2 className="size-3.5" />
                                        </motion.div>
                                    )}
                                </AnimatePresence>
                            </motion.div>
                            {showDots && <ScatterDots />}
                        </div>

                        {/* Content */}
                        <div className="flex-1 min-w-0 pr-4">
                            <AnimatePresence mode="wait">
                                {isDone ? (
                                    <motion.div
                                        key="done"
                                        initial={{ opacity: 0, y: 3 }}
                                        animate={{ opacity: 1, y: 0 }}
                                        transition={{ duration: 0.25, delay: 0.05 }}
                                        className="flex flex-col gap-1"
                                    >
                                        <span className="text-[11px] font-medium uppercase tracking-wide text-muted-foreground/60">
                                            {t('chat.skillExtraction.title')}
                                        </span>

                                        {extractedSkill && (
                                            <>
                                                <div className="flex items-center gap-1.5 mt-0.5">
                                                    <Sparkles className="size-3 text-foreground/40 shrink-0" />
                                                    <span className="text-sm font-medium text-foreground truncate">
                                                        {typedName}
                                                        {typedName.length < (extractedSkill.name?.length || 0) && (
                                                            <span className="inline-block w-[1.5px] h-[13px] ml-px bg-foreground/50 align-text-bottom animate-[blink_1s_step-end_infinite]" />
                                                        )}
                                                    </span>
                                                    <motion.span
                                                        initial={{ opacity: 0 }}
                                                        animate={{ opacity: 1 }}
                                                        transition={{ delay: 0.5 }}
                                                        className={cn(
                                                            'text-[10px] font-medium px-1.5 py-px rounded shrink-0',
                                                            extractedSkill.action === 'created'
                                                                ? 'bg-foreground/5 text-foreground/50'
                                                                : 'bg-foreground/5 text-foreground/50'
                                                        )}
                                                    >
                                                        {extractedSkill.action === 'created'
                                                            ? t('chat.skillExtraction.created')
                                                            : t('chat.skillExtraction.updated')}
                                                    </motion.span>
                                                </div>

                                                <motion.p
                                                    initial={{ opacity: 0 }}
                                                    animate={{ opacity: 1 }}
                                                    transition={{ delay: 0.6 }}
                                                    className="text-xs text-muted-foreground line-clamp-2 leading-relaxed"
                                                >
                                                    {extractedSkill.description}
                                                </motion.p>

                                                {onViewSkill && (
                                                    <motion.button
                                                        initial={{ opacity: 0 }}
                                                        animate={{ opacity: 1 }}
                                                        transition={{ delay: 0.8 }}
                                                        onClick={() => onViewSkill(extractedSkill.id)}
                                                        className="mt-0.5 inline-flex items-center gap-1 text-xs text-muted-foreground hover:text-foreground transition-colors self-start group/link"
                                                    >
                                                        {t('chat.skillExtraction.viewSkill')}
                                                        <ArrowRight className="size-3 transition-transform group-hover/link:translate-x-0.5" />
                                                    </motion.button>
                                                )}
                                            </>
                                        )}
                                    </motion.div>
                                ) : (
                                    <motion.div
                                        key={`active-${stage}`}
                                        initial={{ opacity: 0 }}
                                        animate={{ opacity: 1 }}
                                        exit={{ opacity: 0 }}
                                        transition={{ duration: 0.2 }}
                                        className="flex items-center min-h-[28px]"
                                    >
                                        <span className="text-xs text-muted-foreground">{message}</span>
                                    </motion.div>
                                )}
                            </AnimatePresence>

                            {/* Progress bar — only during active phases */}
                            <AnimatePresence>
                                {isActive && (
                                    <motion.div
                                        initial={{ opacity: 0 }}
                                        animate={{ opacity: 1 }}
                                        exit={{ opacity: 0 }}
                                        transition={{ duration: 0.3 }}
                                        className="mt-2 h-[2px] rounded-full bg-border/60 overflow-hidden"
                                    >
                                        <motion.div
                                            className="h-full rounded-full bg-foreground/20"
                                            initial={{ width: '0%' }}
                                            animate={{ width: `${progress * 100}%` }}
                                            transition={{ duration: 1, ease: [0.22, 1, 0.36, 1] }}
                                        />
                                    </motion.div>
                                )}
                            </AnimatePresence>
                        </div>
                    </div>
                </div>
            </motion.div>
        </AnimatePresence>
    );
}
