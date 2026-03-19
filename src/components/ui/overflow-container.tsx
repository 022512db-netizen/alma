import * as React from 'react';

import { cn } from '@/lib/utils';

type OverflowContainerProps = React.HTMLAttributes<HTMLDivElement>;

const OverflowContainer = React.forwardRef<HTMLDivElement, OverflowContainerProps>(({ className, children, ...props }, ref) => {
    return (
        <div ref={ref} data-slot="overflow-container" className={cn('min-h-0 overflow-auto', className)} {...props}>
            {children}
        </div>
    );
});

OverflowContainer.displayName = 'OverflowContainer';

export { OverflowContainer };
