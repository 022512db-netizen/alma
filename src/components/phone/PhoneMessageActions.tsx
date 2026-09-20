// Long-press on a message → iOS action sheet (Copy / Share).
//
// The desktop message card shows a hover toolbar; a phone has no hover, and
// the toolbar's 28px targets are wrong for a thumb anyway (ios.css hides
// it). This is the phone's answer: one document-level touch listener on the
// thread, a 500ms hold within 10px, then the sheet. Text comes from the
// card's rendered content so code blocks and lists copy as they read.

import { useEffect, useRef, useState } from 'react';
import { Copy, Share } from 'lucide-react';
import { useI18n } from '@/hooks';
import { PhoneActionSheet, type PhoneAction } from './PhoneSheet';
import './phoneI18n';

const HOLD_MS = 500;
const SLOP_PX = 10;
const CARD_SELECTOR = '.group\\/message';

function cardText(card: HTMLElement): string {
    // Strip the (hidden on phone) toolbar and any timestamps before reading.
    const clone = card.cloneNode(true) as HTMLElement;
    clone.querySelectorAll('[data-phone-strip], button, time, textarea').forEach(n => n.remove());
    return (clone.innerText || clone.textContent || '').trim();
}

export function PhoneMessageActions() {
    const { t } = useI18n();
    const [target, setTarget] = useState<HTMLElement | null>(null);
    const timer = useRef(0);
    const start = useRef<{ x: number; y: number; card: HTMLElement } | null>(null);

    useEffect(() => {
        const clear = () => {
            window.clearTimeout(timer.current);
            timer.current = 0;
            start.current?.card.classList.remove('phone-press');
            start.current = null;
        };
        const onStart = (e: TouchEvent) => {
            if (e.touches.length !== 1) return;
            const el = e.target as HTMLElement | null;
            if (!el || el.closest('button, a, textarea, input, [data-phone-composer], pre')) return;
            const card = el.closest<HTMLElement>(CARD_SELECTOR);
            if (!card) return;
            const t0 = e.touches[0];
            start.current = { x: t0.clientX, y: t0.clientY, card };
            timer.current = window.setTimeout(() => {
                const s = start.current;
                // Detach before styling: clear() would strip the press class.
                start.current = null;
                timer.current = 0;
                if (!s) return;
                s.card.classList.add('phone-press');
                void window.almaHaptics?.impact('medium');
                setTarget(s.card);
            }, HOLD_MS);
        };
        const onMove = (e: TouchEvent) => {
            const s = start.current;
            if (!s) return;
            const t0 = e.touches[0];
            if (Math.abs(t0.clientX - s.x) > SLOP_PX || Math.abs(t0.clientY - s.y) > SLOP_PX) clear();
        };
        document.addEventListener('touchstart', onStart, { passive: true });
        document.addEventListener('touchmove', onMove, { passive: true });
        document.addEventListener('touchend', clear, { passive: true });
        document.addEventListener('touchcancel', clear, { passive: true });
        return () => {
            clear();
            document.removeEventListener('touchstart', onStart);
            document.removeEventListener('touchmove', onMove);
            document.removeEventListener('touchend', clear);
            document.removeEventListener('touchcancel', clear);
        };
    }, []);

    const close = () => {
        target?.classList.remove('phone-press');
        setTarget(null);
    };

    const actions: PhoneAction[] = [
        {
            id: 'copy',
            label: t('phone.message.copy', 'Copy'),
            icon: <Copy size={20} />,
            onSelect: () => {
                if (!target) return;
                void navigator.clipboard?.writeText(cardText(target)).then(() => window.almaHaptics?.notify('success'));
            },
        },
        ...(typeof navigator.share === 'function'
            ? [
                  {
                      id: 'share',
                      label: t('phone.message.share', 'Share'),
                      icon: <Share size={20} />,
                      onSelect: () => {
                          if (!target) return;
                          void navigator.share({ text: cardText(target) }).catch(() => undefined);
                      },
                  } satisfies PhoneAction,
              ]
            : []),
    ];

    return <PhoneActionSheet open={target !== null} onClose={close} actions={actions} />;
}
