import { usePoll } from '@inertiajs/react';
import { useEffect } from 'react';

import type { FeedSource } from '@/hooks/use-sources';

const RETRY_POLL_MS = 15_000;
const FETCH_POLL_MS = 1_000;

const retrying = (source: FeedSource) => source.fetchStatus === 'unavailable' && !source.muted;

export function useSourcePolling(pendingFetches: number, sources: FeedSource[], only: string[]) {
    const fetchPoll = usePoll(FETCH_POLL_MS, { only }, { autoStart: false });
    const retryPoll = usePoll(RETRY_POLL_MS, { only }, { autoStart: false });
    const fetching = pendingFetches > 0;
    const waitingOnRetry = sources.some(retrying) && !fetching;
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
