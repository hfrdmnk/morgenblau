import { usePoll } from '@inertiajs/react';
import { useEffect } from 'react';

const RETRY_POLL_MS = 15_000;
const FETCH_POLL_MS = 1_000;

export function useSourcePolling(pendingFetches: number, retrying: boolean, only: string[]) {
    const fetchPoll = usePoll(FETCH_POLL_MS, { only }, { autoStart: false });
    const retryPoll = usePoll(RETRY_POLL_MS, { only }, { autoStart: false });
    const fetching = pendingFetches > 0;
    const waitingOnRetry = retrying && !fetching;
    useWhile(fetching, fetchPoll);
    useWhile(waitingOnRetry, retryPoll);
}

function useWhile(active: boolean, { start, stop }: { start: () => void; stop: () => void }) {
    useEffect(() => {
        if (!active) return;
        start();
        return stop;
    }, [active, start, stop]);
}
