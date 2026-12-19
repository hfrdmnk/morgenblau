import { router } from '@inertiajs/react';
import { useRef, type ReactNode, type RefObject } from 'react';

import { AddSourceActions, EditNewsletterSheet, EditSourceSheet } from '@/components/add-source-dialog';
import { FeedHealth, GeneratedNote } from '@/components/feed-health';
import { ItemList, ListItem } from '@/components/item-list';
import { NewsletterAddressField } from '@/components/newsletter-address';
import { RecommendationsEditor, type RecommendationsDraft } from '@/components/recommendations-editor';
import { EmptyState } from '@/components/status-state';
import { Skeleton } from '@/components/ui/skeleton';
import { PageSection } from '@/components/page-section';
import { Frame } from '@/design/frame';
import { Text } from '@/design/text';
import { GeneratedMark, PrimaryMark } from '@/components/ui/source-mark';
import { TooltipProvider } from '@/components/ui/tooltip';
import { useSearch } from '@/hooks/use-app-location';
import { useDocumentTitle } from '@/hooks/use-document-title';
import { useSourcePolling } from '@/hooks/use-source-polling';
import type { FeedSource, NewsletterSource } from '@/hooks/use-sources';
import { newsletterSourceHref, sourceHref, sourcesView } from '@/lib/paths';
import { displayURL, groupByInitial } from '@/lib/source-display';

type RemovedFocus = RefObject<HTMLHeadingElement | null>;

type Newsletters = { active: NewsletterSource[]; stopped: NewsletterSource[] };

type SourcesProps = {
    sources?: FeedSource[];
    newsletters?: Newsletters;
    recommendations?: RecommendationsDraft;
    pendingFetches?: number;
};

const VIEW_TITLES = { feeds: 'Feeds', newsletters: 'Newsletters', recommendations: 'Recommendations' } as const;

const FEED_PROPS = ['sources', 'pendingFetches'];

function reloadFeeds() {
    router.reload({ only: FEED_PROPS });
}

function reloadNewsletters() {
    router.reload({ only: ['newsletters'] });
}

export default function Sources({ sources, newsletters, recommendations, pendingFetches = 0 }: SourcesProps) {
    const heading = useRef<HTMLHeadingElement>(null);
    const view = sourcesView(useSearch());
    useSourcePolling(pendingFetches, sources ?? [], FEED_PROPS);
    useDocumentTitle(VIEW_TITLES[view]);
    return (
        <Frame
            as="main"
            aria-label="Sources"
            gap="5xl"
            id="main"
            maxWidth="3xl"
            paddingX={{ base: 'xl', sm: '3xl' }}
            width="full"
        >
            <Text as="h1" visuallyHidden ref={heading} tabIndex={-1}>
                {VIEW_TITLES[view]}
            </Text>
            <TooltipProvider>
                {view === 'feeds' ? <FeedList feeds={sources} removedFocus={heading} /> : null}
                {view === 'newsletters' ? <NewsletterList newsletters={newsletters} removedFocus={heading} /> : null}
                {view === 'recommendations' ? <RecommendationsEditor draft={recommendations} feeds={sources} /> : null}
            </TooltipProvider>
        </Frame>
    );
}

const SAMPLE_FEEDS: FeedSource[] = [
    'Example Publication',
    'Another Example Journal',
    'Sample Weekly',
    'Example Notes',
].map((title, index) => ({
    rkey: `${index}`,
    title,
    feedUrl: 'https://example.com/feed.xml',
    siteUrl: 'https://example.com',
    primary: index === 0,
    fetchStatus: 'ready',
}));

const SAMPLE_NEWSLETTERS: NewsletterSource[] = ['Example Newsletter', 'Sample Dispatch'].map((title, index) => ({
    id: `${index}`,
    title,
    senderAddress: 'hello@example.com',
    primary: false,
    canUnsubscribe: false,
    tags: [],
}));

function FeedList({ feeds, removedFocus }: { feeds?: FeedSource[]; removedFocus: RemovedFocus }) {
    return (
        <PageSection title="Feeds">
            <Skeleton data={feeds} label="Loading feeds" sample={SAMPLE_FEEDS}>
                {(feeds) =>
                    feeds.length ? (
                        <LetterGroups
                            sources={feeds}
                            label={(source) => sourceLabel(source.title, source.siteUrl || source.feedUrl)}
                            row={(source) => (
                                <SourceRow
                                    key={source.rkey}
                                    href={sourceHref(source.rkey)}
                                    title={source.title}
                                    identity={source.siteUrl || source.feedUrl}
                                    favicon={source.faviconUrl}
                                    primary={source.primary}
                                    generated={Boolean(source.generated)}
                                    health={
                                        <FeedHealth
                                            labelled
                                            source={source}
                                            waitingChannels={waitingOnYouTube(feeds)}
                                        />
                                    }
                                    note={<GeneratedNote source={source} />}
                                    menu={
                                        <EditSourceSheet
                                            onChanged={reloadFeeds}
                                            removedFocus={removedFocus}
                                            source={source}
                                        />
                                    }
                                />
                            )}
                        />
                    ) : (
                        <EmptyState
                            symbol="streams"
                            title="No feeds yet."
                            description="Add a blog or a YouTube channel, and its posts show up in your digest."
                            action={<AddSourceActions add="Add a feed" />}
                        />
                    )
                }
            </Skeleton>
        </PageSection>
    );
}

function NewsletterList({ newsletters, removedFocus }: { newsletters?: Newsletters; removedFocus: RemovedFocus }) {
    return (
        <>
            <PageSection title="Newsletters">
                <Skeleton
                    data={newsletters}
                    label="Loading newsletters"
                    sample={{ active: SAMPLE_NEWSLETTERS, stopped: [] }}
                >
                    {(loaded) => (
                        <ActiveNewsletters
                            newsletters={loaded}
                            onChanged={reloadNewsletters}
                            removedFocus={removedFocus}
                        />
                    )}
                </Skeleton>
            </PageSection>
            <StoppedNewsletters
                onChanged={reloadNewsletters}
                removedFocus={removedFocus}
                sources={newsletters?.stopped ?? []}
            />
        </>
    );
}

function ActiveNewsletters({
    newsletters: { active, stopped },
    onChanged,
    removedFocus,
}: {
    newsletters: Newsletters;
    onChanged: () => void;
    removedFocus: RemovedFocus;
}) {
    if (active.length) return <NewsletterRows onChanged={onChanged} removedFocus={removedFocus} sources={active} />;
    if (stopped.length) {
        return (
            <Text size="sm" tone="muted">
                Newsletters appear here when mail arrives at your private address.
            </Text>
        );
    }
    return (
        <EmptyState
            symbol="streams"
            title="No newsletters yet."
            description="Sign up to a newsletter with this address, and its issues show up here."
            action={<NewsletterAddressField plain />}
        />
    );
}

function StoppedNewsletters({
    sources,
    onChanged,
    removedFocus,
}: {
    sources: NewsletterSource[];
    onChanged: () => void;
    removedFocus: RemovedFocus;
}) {
    if (!sources.length) return null;
    return (
        <PageSection title="Stopped newsletters">
            <NewsletterRows onChanged={onChanged} removedFocus={removedFocus} sources={sources} stopped />
        </PageSection>
    );
}

function NewsletterRows({
    sources,
    stopped = false,
    onChanged,
    removedFocus,
}: {
    sources: NewsletterSource[];
    stopped?: boolean;
    onChanged: () => void;
    removedFocus: RemovedFocus;
}) {
    return (
        <LetterGroups
            sources={sources}
            label={(source) => sourceLabel(source.title, source.senderAddress)}
            row={(source) => (
                <SourceRow
                    key={source.id}
                    href={newsletterSourceHref(source.id)}
                    title={source.title}
                    identity={source.senderAddress}
                    primary={!stopped && source.primary}
                    menu={
                        <EditNewsletterSheet
                            onChanged={onChanged}
                            removedFocus={removedFocus}
                            source={source}
                            stopped={stopped}
                        />
                    }
                />
            )}
        />
    );
}

function LetterGroups<T>({
    sources,
    label,
    row,
}: {
    sources: T[];
    label: (source: T) => string;
    row: (source: T) => ReactNode;
}) {
    return (
        <Frame gap="5xl">
            {groupByInitial(sources, label).map(({ initial, items }) => (
                <Frame key={initial} gap="xl">
                    <Text as="h3" size="sm" weight="medium" tone="subtle">
                        {initial}
                    </Text>
                    <ItemList>{items.map(row)}</ItemList>
                </Frame>
            ))}
        </Frame>
    );
}

function waitingOnYouTube(feeds: FeedSource[]) {
    return feeds.filter((feed) => feed.youtubeOutage).length;
}

function sourceLabel(title: string | undefined, identity: string): string {
    return title || displayURL(identity);
}

function SourceRow({
    href,
    title,
    identity,
    favicon,
    primary,
    generated = false,
    health,
    note,
    menu,
}: {
    href: string;
    title?: string;
    identity: string;
    favicon?: string;
    primary: boolean;
    generated?: boolean;
    health?: ReactNode;
    note?: ReactNode;
    menu: ReactNode;
}) {
    return (
        <ListItem
            href={href}
            title={sourceLabel(title, identity)}
            icon={favicon}
            mark={primary ? <PrimaryMark size="sm" /> : undefined}
            note={note}
            meta={displayURL(identity)}
            status={
                <>
                    {generated ? <GeneratedMark size="sm" tucked /> : null}
                    {health}
                </>
            }
            actions={menu}
        />
    );
}
