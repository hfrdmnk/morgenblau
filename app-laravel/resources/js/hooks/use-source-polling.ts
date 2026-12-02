import { usePoll } from '@inertiajs/react';
import { useEffect } from 'react';

const QUIET_POLL_MS = 15_000;
const FETCH_POLL_MS = 1_000;

export function useSourcePolling(pendingFetches: number, only: string[]) {
    usePoll(QUIET_POLL_MS, { only });
    const { start, stop } = usePoll(FETCH_POLL_MS, { only }, { autoStart: false });
    const fetching = pendingFetches > 0;
    useEffect(() => {
        if (!fetching) return;
        start();
        return stop;
    }, [fetching, start, stop]);
}
