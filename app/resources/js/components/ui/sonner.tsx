import type { ReactNode } from 'react';
import { toast, Toaster as Sonner } from 'sonner';

import { AlertIcon, ArrowRightIcon, CheckIcon, InfoIcon, LoadingIcon } from '@/components/icons';
import { Button } from '@/components/ui/button';
import { useMediaQuery } from '@/hooks/use-media-query';

export function Toaster() {
    const wide = useMediaQuery('(min-width: 40rem)');
    return (
        <Sonner
            position={wide ? 'bottom-left' : 'top-center'}
            offset={{ top: 'calc(1.5rem + env(safe-area-inset-top))' }}
            mobileOffset={{ top: 'calc(1rem + env(safe-area-inset-top))' }}
            icons={{
                success: <CheckIcon size="md" tone="success-icon" />,
                error: <AlertIcon size="md" tone="error-icon" />,
                warning: <AlertIcon size="md" tone="warning" />,
                info: <InfoIcon size="md" tone="neutral" />,
                loading: <LoadingIcon size="md" tone="neutral" />,
            }}
            toastOptions={{
                unstyled: true,
                classNames: {
                    toast: 'flex w-full items-start gap-3 rounded-lg bg-popover p-4 font-sans text-sm text-popover-foreground shadow-popover',
                    icon: 'flex h-lh shrink-0 items-center',
                    content: 'flex min-w-0 flex-1 flex-col gap-1',
                    title: 'font-medium',
                    description: 'text-muted-foreground',
                },
            }}
        />
    );
}

export function ToastAction({
    id,
    onClick,
    children,
}: {
    id: string | number;
    onClick: () => void;
    children: ReactNode;
}) {
    return (
        <Button
            onClick={() => {
                toast.dismiss(id);
                onClick();
            }}
            size="inline"
            variant="quiet"
        >
            {children}
        </Button>
    );
}

export function LinkToast({
    title,
    description,
    onClick,
}: {
    title: string;
    description: string;
    onClick: () => void;
}) {
    return (
        <button
            className="group -m-4 flex w-bleed-4 cursor-pointer items-start gap-3 rounded-lg p-4 text-left font-normal"
            onClick={onClick}
            type="button"
        >
            <span className="flex h-lh shrink-0 items-center">
                <CheckIcon size="md" tone="success-icon" />
            </span>
            <span className="flex min-w-0 flex-1 flex-col gap-1">
                <span className="flex items-center gap-1.5 font-medium">
                    {title}
                    <span className="flex transition-transform duration-(--motion-duration-fast) ease-out group-hover:translate-x-0.5">
                        <ArrowRightIcon size="sm" tone="muted" />
                    </span>
                </span>
                <span className="text-muted-foreground">{description}</span>
            </span>
        </button>
    );
}
