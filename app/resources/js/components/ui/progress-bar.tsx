import type { ComponentProps } from 'react';

import { cn } from 'cn';

type ProgressBarProps = Omit<ComponentProps<'div'>, 'className' | 'style' | 'children' | 'role'> & {
    value: number;
    max: number;
    tone?: 'neutral' | 'atmosphere';
};

const fills = { neutral: 'bg-neutral', atmosphere: 'bg-atmosphere-blue' };

function ProgressBar({ value, max, tone = 'neutral', ...props }: ProgressBarProps) {
    return (
        <div
            data-slot="progress-bar"
            className="h-1.5 overflow-hidden rounded-sm bg-track"
            role="progressbar"
            aria-valuenow={value}
            aria-valuemin={0}
            aria-valuemax={max}
            {...props}
        >
            <div
                className={cn(
                    'h-full w-full rounded-sm transition-transform duration-(--motion-duration-overlay) ease-in-out motion-reduce:transition-none',
                    fills[tone],
                )}
                style={{ transform: `translateX(${(value / max - 1) * 100}%)` }}
            />
        </div>
    );
}

export { ProgressBar };
