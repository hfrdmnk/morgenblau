import { Popover } from '@base-ui/react/popover';
import type { ReactNode } from 'react';

import { EyeIcon, GeneratedIcon, PrimaryIcon, type IconProps } from '@/components/icons';
import { Badge } from '@/components/ui/badge';
import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/ui/tooltip';
import { cn } from 'cn';

type MarkSize = NonNullable<IconProps['size']>;

function PrimaryMark({ size }: { size: MarkSize }) {
    return (
        <Mark label="Primary">
            <PrimaryIcon aria-hidden size={size} tone="source-primary" />
        </Mark>
    );
}

function GeneratedMark({ size, tucked = false }: { size: MarkSize; tucked?: boolean }) {
    return (
        <Mark label="Generated feed" tucked={tucked}>
            <GeneratedIcon aria-hidden size={size} tone="source-generated" />
        </Mark>
    );
}

function Mark({ label, tucked = false, children }: { label: string; tucked?: boolean; children: ReactNode }) {
    return (
        <Tooltip>
            <TooltipTrigger
                render={
                    <span aria-label={label} className={cn('inline-flex shrink-0', tucked && '-ms-1')} role="img" />
                }
            >
                {children}
            </TooltipTrigger>
            <TooltipContent>{label}</TooltipContent>
        </Tooltip>
    );
}

const PUBLIC_FOLLOW = 'standard.site has no private follows, so anyone can see that you follow this publication.';

function StandardfeedMark({ explained = true }: { explained?: boolean }) {
    return (
        <span
            aria-label={explained ? undefined : 'standard.site publication, public follow'}
            className="inline-flex shrink-0 items-center gap-1.5"
            role={explained ? undefined : 'img'}
        >
            <Badge variant="pill">standard.site</Badge>
            {explained ? <PublicFollowTip /> : <EyeIcon aria-hidden size="sm" />}
        </span>
    );
}

function PublicFollowTip() {
    return (
        <Popover.Root>
            <Popover.Trigger
                aria-label="Public follow"
                className="relative inline-flex size-5 cursor-pointer items-center justify-center rounded-sm transition-[color] duration-(--motion-duration-fast) before:absolute before:-inset-2 hover:text-foreground"
                delay={150}
                openOnHover
            >
                <EyeIcon aria-hidden size="md" />
            </Popover.Trigger>
            <Popover.Portal>
                <Popover.Positioner className="isolate z-50" side="bottom" sideOffset={6}>
                    <Popover.Popup className="flex w-max max-w-64 origin-(--transform-origin) flex-col gap-0.5 rounded-md bg-foreground px-2.5 py-1.5 text-xs text-background transition-[opacity,transform] duration-(--motion-duration-fast) ease-out data-[ending-style]:scale-97 data-[ending-style]:opacity-0 data-[starting-style]:scale-97 data-[starting-style]:opacity-0">
                        <Popover.Title className="font-medium">Public follow</Popover.Title>
                        <Popover.Description className="text-pretty">{PUBLIC_FOLLOW}</Popover.Description>
                    </Popover.Popup>
                </Popover.Positioner>
            </Popover.Portal>
        </Popover.Root>
    );
}

const gutters = { row: 'sm:-left-7', title: 'sm:-left-8' };

function GutterMark({ offset, children }: { offset: keyof typeof gutters; children: ReactNode }) {
    return (
        <span className={cn('flex shrink-0 sm:absolute sm:top-1/2 sm:-translate-y-1/2', gutters[offset])}>
            {children}
        </span>
    );
}

export { GeneratedMark, GutterMark, PrimaryMark, StandardfeedMark };
