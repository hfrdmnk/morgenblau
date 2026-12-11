import { useEffect, useState } from 'react';

import { subscriptionChanges, type GeneratedHealth } from '@/lib/add-source';
import { api, ApiError } from '@/lib/api';
import { PATHS } from '@/lib/paths';

export type FeedSource = {
    rkey: string;
    kind?: 'rss' | 'standardfeed';
    publication?: string;
    title?: string;
    feedUrl: string;
    siteUrl?: string;
    faviconUrl?: string;
    primary: boolean;
    tags?: string[];
    muted?: boolean;
    fetchStatus: 'waiting' | 'ready' | 'unavailable';
    lastFetchedAt?: string;
    nextFetchAt?: string;
    youtubeOutage?: boolean;
    generated?: { health: GeneratedHealth; healthReason: string };
};

export type FeedSourceDetail = FeedSource & {
    frequency?: string;
    lastPublishedAt?: string;
    totalEntries: number;
};

export type NewsletterSource = {
    id: string;
    title: string;
    senderAddress: string;
    primary: boolean;
    canUnsubscribe: boolean;
    latestEntrySlug?: string;
    tags: string[];
};

export type NewsletterSourceDetail = NewsletterSource & {
    senderName: string | null;
    status: 'active' | 'stopped';
    lastReceivedAt: string | null;
    frequency: string;
    issueCount: number;
};

export type SourceEntry = {
    id: number | string;
    entrySlug: string;
    title: string | null;
    url?: string;
    contentType: string;
    publishedAt: string;
};

type State<T> = { status: 'loading' } | { status: 'loaded'; data: T } | { status: 'error'; notFound?: boolean };

export function useSources<T>(path: string | null) {
    const [state, setState] = useState<State<T> & { path?: string | null }>({ status: 'loading' });
    const [attempt, setAttempt] = useState(0);

    useEffect(() => {
        if (!path) return;
        const controller = new AbortController();
        const refresh = () => setAttempt((value) => value + 1);
        if (path === PATHS.sourceFeeds) {
            subscriptionChanges.addEventListener('change', refresh);
        }
        async function load(from: string) {
            try {
                const data = await api<T>(from, { signal: controller.signal, offline: true });
                if (!controller.signal.aborted) setState({ status: 'loaded', data, path });
            } catch (error) {
                if (!controller.signal.aborted) {
                    const notFound = error instanceof ApiError && error.status === 404;
                    setState((previous) =>
                        previous.status === 'loaded' && previous.path === path && !notFound
                            ? previous
                            : { status: 'error', notFound, path },
                    );
                }
            }
        }
        void load(path);
        return () => {
            controller.abort();
            subscriptionChanges.removeEventListener('change', refresh);
        };
    }, [path, attempt]);

    function retry() {
        setState({ status: 'loading', path });
        refresh();
    }

    function refresh() {
        setAttempt((value) => value + 1);
    }

    const current: State<T> = state.path === path ? state : { status: 'loading' };
    return { ...current, retry, refresh };
}
