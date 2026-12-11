import { router, usePoll } from '@inertiajs/react';
import { useEffect } from 'react';

import { subscriptionChanges } from '@/lib/add-source';

const COLLECTING_POLL_MS = 1_000;

export function useCollectingUpdates(collecting: boolean, entries: string, props: string[]) {
    const { start, stop } = usePoll(COLLECTING_POLL_MS, { only: [entries] }, { autoStart: false });
    useEffect(() => {
        if (!collecting) return;
        start();
        return stop;
    }, [collecting, start, stop]);
    useEffect(() => {
        const refresh = () => router.reload({ only: props });
        subscriptionChanges.addEventListener('change', refresh);
        return () => subscriptionChanges.removeEventListener('change', refresh);
    }, [props]);
}
