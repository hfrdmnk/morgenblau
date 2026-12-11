import { AddSourceActions } from '@/components/add-source-dialog';
import { BackLink } from '@/components/back-link';
import { ItemList, ListItem } from '@/components/item-list';
import { EmptyState } from '@/components/status-state';
import { Link } from '@/components/ui/link';
import { Skeleton } from '@/components/ui/skeleton';
import { Frame } from '@/design/frame';
import { Text } from '@/design/text';
import { useCollectingUpdates } from '@/hooks/use-collecting-updates';
import { useDocumentTitle } from '@/hooks/use-document-title';
import type { CatchupData, CatchupEntry } from '@/lib/digest';
import { entryHref, PATHS, readerSourceHref } from '@/lib/paths';

const weekday = new Intl.DateTimeFormat(undefined, { weekday: 'long' });
const CATCHUP_PROPS = ['catchup', 'hasSources'];

const SAMPLE_SOURCE = { title: 'Example Publication', siteUrl: 'https://example.com', faviconUrl: null };
const SAMPLE_CATCHUP: CatchupData & { hasSources: boolean } = {
    hasSources: true,
    hasActiveJob: false,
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

export default function Catchup({ catchup, hasSources }: { catchup?: CatchupData; hasSources?: boolean }) {
    useDocumentTitle('From the past week');
    useCollectingUpdates(catchup?.hasActiveJob ?? false, 'catchup', CATCHUP_PROPS);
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
            <CatchupContent catchup={catchup} hasSources={hasSources} />
        </Frame>
    );
}

function loadedWeek(catchup?: CatchupData, hasSources?: boolean) {
    if (!catchup || hasSources === undefined) return null;
    if (catchup.hasActiveJob && catchup.entries.length === 0) return null;
    return { ...catchup, hasSources };
}

function CatchupContent({ catchup, hasSources }: { catchup?: CatchupData; hasSources?: boolean }) {
    return (
        <Skeleton data={loadedWeek(catchup, hasSources)} label="Loading the past week" sample={SAMPLE_CATCHUP}>
            {({ entries, hasSources }) =>
                entries.length === 0 ? (
                    <EmptyCatchup hasSources={hasSources} />
                ) : (
                    <ItemList ordered>
                        {entries.map((entry) => (
                            <CatchupItem entry={entry} key={entry.entrySlug} />
                        ))}
                    </ItemList>
                )
            }
        </Skeleton>
    );
}

function EmptyCatchup({ hasSources }: { hasSources: boolean }) {
    if (!hasSources)
        return (
            <EmptyState
                symbol="calm"
                title="Nothing to catch up on yet."
                description="Follow a site or a newsletter, and its posts from the past week show up here."
                action={<AddSourceActions add="Add your first source" />}
            />
        );
    return (
        <EmptyState
            symbol="calm"
            title="A quiet week."
            description="None of your sources published anything in the seven days before today."
        />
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
