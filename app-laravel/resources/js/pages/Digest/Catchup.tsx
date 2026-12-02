import { BackLink } from '@/components/back-link';
import { ItemList, ListError, ListItem } from '@/components/item-list';
import { EmptyState } from '@/components/status-state';
import { Link } from '@/components/ui/link';
import { Skeleton } from '@/components/ui/skeleton';
import { Frame } from '@/design/frame';
import { Text } from '@/design/text';
import type { DigestEntry } from '@/hooks/use-digest';
import { useDocumentTitle } from '@/hooks/use-document-title';
import { useSources } from '@/hooks/use-sources';
import { catchupApiPath, entryHref, PATHS, readerSourceHref } from '@/lib/paths';

type CatchupEntry = DigestEntry & { publishedAt: string };
type CatchupResponse = { entries: CatchupEntry[] };

const weekday = new Intl.DateTimeFormat(undefined, { weekday: 'long' });

const SAMPLE_SOURCE = { title: 'Example Publication', siteUrl: 'https://example.com', faviconUrl: null };
const SAMPLE_CATCHUP: CatchupResponse = {
    entries: [
        'A sample headline that runs about as long as most do',
        'A shorter sample headline',
        'Another sample headline of a typical length',
    ].map((title, index) => ({
        id: index + 1,
        entrySlug: `${index}`,
        title,
        body: null,
        publishedAt: '2026-01-01T12:00:00Z',
        source: SAMPLE_SOURCE,
    })),
};

export default function Catchup() {
    useDocumentTitle('From the past week');
    const catchup = useSources<CatchupResponse>(catchupApiPath(Intl.DateTimeFormat().resolvedOptions().timeZone));
    return (
        <Frame as="main" gap="3xl" id="main" maxWidth="3xl" paddingX={{ base: 'xl', sm: '3xl' }} width="full">
            <Frame align="start" aria-label="Past week" as="nav">
                <BackLink href={PATHS.digest} label="Back to digest" />
            </Frame>
            <Frame gap="s">
                <Text as="h1" size="base" tone="muted" weight="book">
                    From the past week
                </Text>
                <Text size="sm" tone="subtle">
                    A source that publishes less frequently ranks higher.
                </Text>
            </Frame>
            <Skeleton
                data={catchup.status === 'loaded' ? catchup.data : null}
                error={
                    catchup.status === 'error' ? <ListError label="the past week" retry={catchup.retry} /> : undefined
                }
                label="Loading the past week"
                sample={SAMPLE_CATCHUP}
            >
                {({ entries }) =>
                    entries.length === 0 ? (
                        <EmptyState
                            symbol="calm"
                            title="A quiet week."
                            description="None of your sources published anything in the seven days before today."
                        />
                    ) : (
                        <ItemList ordered>
                            {entries.map((entry) => (
                                <CatchupItem entry={entry} key={entry.entrySlug} />
                            ))}
                        </ItemList>
                    )
                }
            </Skeleton>
        </Frame>
    );
}

function CatchupItem({ entry }: { entry: CatchupEntry }) {
    const meta = [entry.source.title, weekday.format(new Date(entry.publishedAt))].filter(Boolean).join(' · ');
    const sourceHref = readerSourceHref(entry.source);
    return (
        <ListItem
            href={entryHref(entry.entrySlug, PATHS.catchup)}
            icon={entry.source.faviconUrl}
            meta={
                sourceHref ? (
                    <Link href={sourceHref} variant="quiet">
                        {meta}
                    </Link>
                ) : (
                    meta
                )
            }
            title={entry.title || 'Untitled'}
        />
    );
}
