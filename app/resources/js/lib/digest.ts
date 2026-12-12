type Source = {
    kind?: string;
    id?: string;
    rkey?: string;
    title: string | null;
    feedUrl?: string;
    siteUrl: string | null;
    faviconUrl?: string | null;
    primary?: boolean;
};

export type DigestEntry = {
    id: number | string;
    entrySlug: string;
    title: string | null;
    url?: string;
    body: string | null;
    image?: string;
    source: Source;
};

export type DigestData = {
    date: string;
    entries: DigestEntry[];
    hasActiveJob: boolean;
    storageCheckFailed: boolean;
};

export type CatchupEntry = DigestEntry & { publishedAt: string };

export type CatchupData = { entries: CatchupEntry[]; hasActiveJob: boolean };

export function readerTimezone(): string {
    return Intl.DateTimeFormat().resolvedOptions().timeZone;
}
