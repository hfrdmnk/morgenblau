import { cva } from 'class-variance-authority';
import type { ReactNode } from 'react';

import { cn } from 'cn';

const card = cva('flex items-start gap-3 rounded-lg p-4', {
    variants: { tone: { neutral: 'bg-secondary', blue: 'bg-fact-blue' } },
});

const inks = {
    neutral: { icon: 'text-muted-foreground', title: 'text-foreground', body: 'text-muted-foreground' },
    blue: { icon: 'text-fact-blue-icon', title: 'text-fact-blue-title', body: 'text-fact-blue-body' },
};

const lifts = { centred: 'translate-y-(--fact-icon-lift)', low: 'translate-y-(--fact-icon-lift-low)' };

type FactCardProps = {
    icon: ReactNode;
    title?: ReactNode;
    children: ReactNode;
    tone?: keyof typeof inks;
    iconLift?: keyof typeof lifts;
};

function FactCard({ icon, title, children, tone = 'neutral', iconLift = 'centred' }: FactCardProps) {
    const ink = inks[tone];
    return (
        <li data-slot="fact-card" className={card({ tone })}>
            <span aria-hidden className={cn('fact-icon', ink.icon, lifts[iconLift])}>
                {icon}
            </span>
            <span className="flex flex-col gap-0.5">
                {title ? <span className={cn('text-sm font-medium', ink.title)}>{title}</span> : null}
                <span className={cn('text-sm text-pretty', ink.body)}>{children}</span>
            </span>
        </li>
    );
}

function FactCards({ children }: { children: ReactNode }) {
    return <ul className="flex flex-col gap-2">{children}</ul>;
}

export { FactCard, FactCards };
