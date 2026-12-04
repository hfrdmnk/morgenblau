import { router } from '@inertiajs/react';

import { EditSourceSheet } from '@/components/add-source-dialog';
import { SourceHealth } from '@/components/feed-health';
import { Skeleton } from '@/components/ui/skeleton';
import { SourceDetailPage, SourceEntries, SourceHeader, SourceUnavailable } from '@/components/source-detail';
import { Link } from '@/components/ui/link';
import { Text } from '@/design/text';
import { GeneratedMark } from '@/components/ui/source-mark';
import { useAppLocation } from '@/hooks/use-app-location';
import { useDocumentTitle } from '@/hooks/use-document-title';
import { useFeedSourceCommands } from '@/hooks/use-source-commands';
import { useSourcePolling } from '@/hooks/use-source-polling';
import type { FeedSourceDetail, SourceEntry } from '@/hooks/use-sources';
import { httpURL } from '@/lib/reader';
import { PATHS, sourceHref } from '@/lib/paths';
import { displayURL, feedFacts, feedSite, feedTitle } from '@/lib/source-display';

type SourceProps = {
    rkey: string;
    source: FeedSourceDetail | null;
    entries?: SourceEntry[];
    pendingFetches: number;
};

const SOURCE_PROPS = ['source', 'entries', 'pendingFetches'];

function reload() {
    router.reload({ only: SOURCE_PROPS });
}

export default function Source({ rkey, source, entries, pendingFetches }: SourceProps) {
    const [, navigate] = useAppLocation();
    useSourcePolling(pendingFetches, SOURCE_PROPS);
    useDocumentTitle(source ? feedTitle(source) : 'Source');
    useFeedSourceCommands(source, entries);

    return (
        <SourceDetailPage>
            <Skeleton
                data={source}
                error={
                    source ? undefined : (
                        <SourceUnavailable
                            label="this source"
                            state={{ status: 'error', notFound: true, retry: reload, refresh: reload }}
                        />
                    )
                }
                label="Loading this source"
                sample={SAMPLE_SOURCE}
            >
                {(data) => (
                    <>
                        <FeedSourceHeader onChanged={reload} onRemoved={() => navigate(PATHS.sources)} source={data} />
                        <SourceEntries
                            empty="No posts have arrived from this source yet."
                            from={sourceHref(rkey)}
                            state={
                                entries
                                    ? { status: 'loaded', data: entries, retry: reload, refresh: reload }
                                    : { status: 'loading', retry: reload, refresh: reload }
                            }
                            title="Posts"
                        />
                    </>
                )}
            </Skeleton>
        </SourceDetailPage>
    );
}

const SAMPLE_SOURCE: FeedSourceDetail = {
    rkey: 'sample',
    title: 'Example Publication',
    feedUrl: 'https://example.com/feed.xml',
    siteUrl: 'https://example.com',
    primary: false,
    fetchStatus: 'ready',
    frequency: 'weekly',
    totalEntries: 12,
    lastPublishedAt: '2026-01-01T00:00:00Z',
};

function FeedSourceHeader({
    source,
    onChanged,
    onRemoved,
}: {
    source: FeedSourceDetail;
    onChanged: () => void;
    onRemoved: () => void;
}) {
    const site = feedSite(source);
    const title = feedTitle(source);
    return (
        <SourceHeader
            facts={feedFacts(source)}
            health={<SourceHealth source={source} />}
            icon={source.faviconUrl}
            identity={
                <>
                    <SiteLink url={site} />
                    {source.generated ? <GeneratedMark size="md" /> : null}
                </>
            }
            menu={<EditSourceSheet onChanged={onChanged} onRemoved={onRemoved} source={source} />}
            primary={source.primary}
            tags={source.tags}
            title={title}
        />
    );
}

function SiteLink({ url }: { url: string }) {
    if (!httpURL(url))
        return (
            <Text as="span" break="all">
                {displayURL(url)}
            </Text>
        );
    return (
        <Text as="span" break="all">
            <Link href={url} rel="noopener noreferrer" target="_blank" variant="underline">
                {displayURL(url)}
            </Link>
        </Text>
    );
}
