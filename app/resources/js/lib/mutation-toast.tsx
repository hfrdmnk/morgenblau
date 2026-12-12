import { toast } from 'sonner';

import { ToastAction } from '@/components/ui/sonner';
import { classifyMutationError, describeMutationError } from '@/lib/api';

const RETRY_TOAST_MS = 10_000;
let retryToasts = 0;

export function toastMutationError(error: unknown, fallback: string, retry: () => void) {
    const message = describeMutationError(error, fallback);
    if (classifyMutationError(error) !== 'retry') {
        toast.error(message);
        return;
    }
    retryToasts += 1;
    const id = `mutation-retry-${retryToasts}`;
    toast.error(message, {
        id,
        duration: RETRY_TOAST_MS,
        action: (
            <ToastAction id={id} onClick={retry}>
                Try again
            </ToastAction>
        ),
    });
}
