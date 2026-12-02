import { http } from '@inertiajs/react';
import { useEffect } from 'react';

import { api } from '@/lib/api';
import type { ReaderEntry } from '@/lib/reader';

const OPEN_AFTER_MS = 10_000;

function markOpened(entry: ReaderEntry): Promise<unknown> {
    if (entry.newsletter)
        return http.getClient().request({
            method: 'post',
            url: `/newsletters/messages/${encodeURIComponent(entry.newsletter.messageId)}/open`,
        });
    return api(`/api/entries/${encodeURIComponent(entry.entrySlug)}/open`, { method: 'POST' });
}

export function useEntryOpen(entry: ReaderEntry, live: boolean) {
    useEffect(() => {
        if (!live) return;
        const timer = setTimeout(() => {
            void markOpened(entry).catch(() => {});
        }, OPEN_AFTER_MS);
        return () => clearTimeout(timer);
    }, [entry, live]);
}
