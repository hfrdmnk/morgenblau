import { Dialog } from '@base-ui/react/dialog';
import { useRef, useState, type ReactElement, type ReactNode } from 'react';
import { toast } from 'sonner';

import { CheckIcon, ChevronDownIcon, CopyIcon, DownloadIcon, ExternalLinkIcon, PlusIcon } from '@/components/icons';
import { ItemList, ListItem } from '@/components/item-list';
import { PersonAvatar } from '@/components/person-avatar';
import { Button } from '@/components/ui/button';
import { DialogPanel } from '@/components/ui/dialog';
import { Link } from '@/components/ui/link';
import { MenuButton, MenuList, MenuPopup } from '@/components/ui/menu';
import { Popover, PopoverTrigger } from '@/components/ui/popover';
import { Skeleton } from '@/components/ui/skeleton';
import { Tooltip, TooltipContent, TooltipProvider, TooltipTrigger } from '@/components/ui/tooltip';
import { Frame } from '@/design/frame';
import { Text } from '@/design/text';
import { useAppProfile } from '@/hooks/use-app-profile';
import { copyLink } from '@/hooks/use-copy';
import { useDocumentTitle } from '@/hooks/use-document-title';
import { describeMutationError } from '@/lib/api';
import { submit } from '@/lib/inertia-submit';
import { loginHref, PATHS, recommendationsHref } from '@/lib/paths';
import { displayURL, feedFacts } from '@/lib/source-display';

type RecommendedSource = {
    key: string;
    kind: 'rss' | 'youtube' | 'standardfeed';
    title: string;
    feedUrl?: string;
    siteUrl?: string;
    faviconUrl?: string;
    frequency?: string;
    totalEntries: number;
    lastPublishedAt?: string;
    following: boolean;
};

type Recommendations = {
    did: string;
    handle: string;
    name?: string;
    description?: string;
    displayName?: string;
    avatar?: string;
    readers?: number;
    sources: RecommendedSource[];
};

type Sort = 'title' | 'titleReversed' | 'lastPost' | 'frequency';

const SORTS: { sort: Sort; label: string }[] = [
    { sort: 'title', label: 'A to Z' },
    { sort: 'titleReversed', label: 'Z to A' },
    { sort: 'lastPost', label: 'Last post' },
    { sort: 'frequency', label: 'Most frequent' },
];

const FREQUENCY_ORDER = ['daily', 'weekly', 'biweekly', 'monthly', 'irregular', 'new', 'noPosts'];

export default function ShowRecommendations({
    did,
    recommendations,
}: {
    did: string;
    recommendations?: Recommendations;
}) {
    useDocumentTitle(recommendations ? listTitle(recommendations) : 'Recommendations');
    return (
        <Frame
            as="main"
            align="center"
            gap="7xl"
            id="main"
            minHeight="screen"
            paddingBottom="8xl"
            paddingTop="4xl"
            paddingX={{ base: 'xl', sm: '3xl' }}
        >
            <Link aria-label="Morgenblau" href={PATHS.digest} variant="brand">
                <img src="/favicon.svg" alt="" width={40} height={40} />
            </Link>
            <Frame maxWidth="2xl" width="full">
                <Skeleton data={recommendations} label="Loading recommendations" sample={sample(did)}>
                    {(loaded) => <RecommendationList did={did} recommendations={loaded} />}
                </Skeleton>
            </Frame>
        </Frame>
    );
}

function RecommendationList({ did, recommendations }: { did: string; recommendations: Recommendations }) {
    const [sort, setSort] = useState<Sort>('title');
    const signedIn = useAppProfile() !== null;
    const count = recommendations.sources.length;
    return (
        <TooltipProvider>
            <Frame gap="5xl">
                <ListHeader did={did} recommendations={recommendations} signedIn={signedIn} />
                <Frame as="section" aria-labelledby="sources-title" gap="2xl">
                    <Frame
                        align={{ base: 'start', sm: 'start' }}
                        direction={{ base: 'column', sm: 'row' }}
                        gap="m"
                        justify={{ sm: 'between' }}
                    >
                        <Frame gap="2xs">
                            <Text as="h2" id="sources-title" weight="medium" tone="muted">
                                {count} {count === 1 ? 'source' : 'sources'}
                            </Text>
                            <Text size="sm" tone="subtle">
                                Follow a source and its new posts arrive in your daily digest on Morgenblau.
                            </Text>
                        </Frame>
                        <SortMenu sort={sort} onSortChange={setSort} />
                    </Frame>
                    <ItemList>
                        {sorted(recommendations.sources, sort).map((source) => (
                            <SourceRow did={did} key={source.key} signedIn={signedIn} source={source} />
                        ))}
                    </ItemList>
                </Frame>
            </Frame>
        </TooltipProvider>
    );
}

function ListHeader({
    did,
    recommendations,
    signedIn,
}: {
    did: string;
    recommendations: Recommendations;
    signedIn: boolean;
}) {
    return (
        <Frame as="header" align="center" gap="l">
            <Frame align="center" gap="m">
                <Text as="h1" align="center" size="3xl" tracking="tight" weight="medium" wrap="balance">
                    {listTitle(recommendations)}
                </Text>
                {recommendations.description ? (
                    <Text align="center" tone="muted" wrap="pretty">
                        {recommendations.description}
                    </Text>
                ) : null}
                <Frame align="center" direction="row" gap="s" justify="center" wrap>
                    <PersonAvatar seed={recommendations.did} size="xs" src={recommendations.avatar ?? null} />
                    <Text size="sm" tone="muted">
                        @{recommendations.handle}
                    </Text>
                    {recommendations.readers ? (
                        <>
                            <Text aria-hidden size="sm" tone="subtle">
                                ·
                            </Text>
                            <Text size="sm" tone="subtle">
                                {recommendations.readers} readers added sources from this list
                            </Text>
                        </>
                    ) : null}
                </Frame>
            </Frame>
            <Frame align="center" direction="row" gap="s" justify="center" wrap>
                <Button
                    nativeButton={false}
                    render={<Link download href={`${recommendationsHref(did)}.opml`} target="_self" variant="plain" />}
                    size="sm"
                    variant="quiet"
                >
                    <DownloadIcon /> Download OPML
                </Button>
                {signedIn ? (
                    <FollowAll did={did} sources={recommendations.sources.filter((source) => !source.following)} />
                ) : (
                    <SignInToFollow
                        did={did}
                        trigger={
                            <Button size="sm" variant="quiet">
                                <PlusIcon /> Follow all
                            </Button>
                        }
                    />
                )}
            </Frame>
        </Frame>
    );
}

function SourceRow({ did, source, signedIn }: { did: string; source: RecommendedSource; signedIn: boolean }) {
    const site = source.siteUrl || source.feedUrl;
    return (
        <ListItem
            href={site ?? recommendationsHref(did)}
            title={source.title}
            icon={source.faviconUrl}
            meta={site ? displayURL(site) : undefined}
            note={
                <Text size="sm" tone="subtle">
                    {feedFacts(source).join(' · ')}
                </Text>
            }
            actions={
                <Frame align="center" direction="row" gap="s" shrink={false}>
                    {source.siteUrl ? (
                        <IconAction
                            label="Open site"
                            onClick={() => window.open(source.siteUrl, '_blank', 'noopener,noreferrer')}
                        >
                            <ExternalLinkIcon size="md" />
                        </IconAction>
                    ) : null}
                    {source.feedUrl ? (
                        <IconAction label="Copy feed URL" onClick={() => copyLink(source.feedUrl ?? '')}>
                            <CopyIcon size="md" />
                        </IconAction>
                    ) : null}
                    {signedIn ? (
                        <FollowButton did={did} source={source} />
                    ) : (
                        <SignInToFollow
                            did={did}
                            trigger={
                                <Button aria-label={`Follow ${source.title}`} size="sm" variant="secondary">
                                    Follow
                                </Button>
                            }
                        />
                    )}
                </Frame>
            }
        />
    );
}

function IconAction({ label, onClick, children }: { label: string; onClick: () => void; children: ReactNode }) {
    return (
        <Tooltip>
            <TooltipTrigger render={<Button aria-label={label} onClick={onClick} size="icon-sm" variant="subtle" />}>
                {children}
            </TooltipTrigger>
            <TooltipContent>{label}</TooltipContent>
        </Tooltip>
    );
}

function Unavailable({ reason, children }: { reason: string; children: ReactNode }) {
    return (
        <Tooltip>
            <TooltipTrigger render={<Text as="span" display="inline-flex" />}>{children}</TooltipTrigger>
            <TooltipContent>{reason}</TooltipContent>
        </Tooltip>
    );
}

function SortMenu({ sort, onSortChange }: { sort: Sort; onSortChange: (sort: Sort) => void }) {
    const [open, setOpen] = useState(false);
    const current = SORTS.find((choice) => choice.sort === sort)?.label;
    return (
        <Popover open={open} onOpenChange={setOpen}>
            <PopoverTrigger render={<Button aria-label={`Sort: ${current}`} size="sm" variant="quiet" />}>
                Sort:
                <Text as="span" size="xs" tone="foreground" weight="medium">
                    {current}
                </Text>
                <ChevronDownIcon />
            </PopoverTrigger>
            <MenuPopup align="end">
                <MenuList aria-label="Sort">
                    {SORTS.map((choice) => (
                        <MenuButton
                            aria-current={choice.sort === sort}
                            key={choice.sort}
                            onClick={() => {
                                setOpen(false);
                                onSortChange(choice.sort);
                            }}
                        >
                            <Frame align="start" as="span" grow>
                                {choice.label}
                            </Frame>
                            {choice.sort === sort ? <CheckIcon size="md" /> : null}
                        </MenuButton>
                    ))}
                </MenuList>
            </MenuPopup>
        </Popover>
    );
}

function SignInToFollow({ did, trigger }: { did: string; trigger: ReactElement }) {
    const cancel = useRef<HTMLButtonElement>(null);
    return (
        <Dialog.Root>
            <Dialog.Trigger render={trigger} />
            <DialogPanel
                size="md"
                short
                initialFocus={cancel}
                title="Sign in to follow"
                description="Following needs a Morgenblau account. Sign in with your Atmosphere account, and the sources you follow send their new posts to your daily digest. You come back to this list afterwards."
                buttons={
                    <>
                        <Dialog.Close ref={cancel} render={<Button variant="ghost" />}>
                            Cancel
                        </Dialog.Close>
                        <Button
                            nativeButton={false}
                            render={<Link href={loginHref(recommendationsHref(did))} variant="plain" />}
                        >
                            Sign in
                        </Button>
                    </>
                }
            />
        </Dialog.Root>
    );
}

function FollowButton({ did, source }: { did: string; source: RecommendedSource }) {
    const [busy, setBusy] = useState(false);
    if (source.following) {
        return (
            <Unavailable reason="You already follow this source">
                <Button aria-label={`Following ${source.title}`} disabled size="sm" variant="ghost">
                    <CheckIcon /> Following
                </Button>
            </Unavailable>
        );
    }
    return (
        <Button
            aria-label={`Follow ${source.title}`}
            disabled={busy}
            onClick={() => {
                setBusy(true);
                void follow(did, [source.key], `Couldn’t follow ${source.title}. Try again.`).finally(() =>
                    setBusy(false),
                );
            }}
            size="sm"
            variant="secondary"
        >
            Follow
        </Button>
    );
}

function FollowAll({ did, sources }: { did: string; sources: RecommendedSource[] }) {
    const [open, setOpen] = useState(false);
    const [busy, setBusy] = useState(false);
    const cancel = useRef<HTMLButtonElement>(null);
    const count = sources.length;
    if (count === 0) {
        return (
            <Unavailable reason="You already follow every source on this list">
                <Button disabled size="sm" variant="quiet">
                    <PlusIcon /> Follow all
                </Button>
            </Unavailable>
        );
    }
    return (
        <Dialog.Root
            open={open}
            onOpenChange={(next, details) => {
                if (busy) details.cancel();
                else setOpen(next);
            }}
        >
            <Dialog.Trigger render={<Button size="sm" variant="quiet" />}>
                <PlusIcon /> Follow all
            </Dialog.Trigger>
            <DialogPanel
                size="md"
                short
                initialFocus={cancel}
                title={`Follow ${count} ${count === 1 ? 'source' : 'sources'}?`}
                description="Their new posts arrive in your daily digest. Sources you already follow stay as they are."
                buttons={
                    <>
                        <Dialog.Close disabled={busy} ref={cancel} render={<Button variant="ghost" />}>
                            Cancel
                        </Dialog.Close>
                        <Button
                            disabled={busy}
                            onClick={() => {
                                setBusy(true);
                                void follow(
                                    did,
                                    sources.map((source) => source.key),
                                    'Couldn’t follow these sources. Try again.',
                                ).then((done) => {
                                    setBusy(false);
                                    if (done) setOpen(false);
                                });
                            }}
                        >
                            {busy ? 'Following…' : 'Follow sources'}
                        </Button>
                    </>
                }
            />
        </Dialog.Root>
    );
}

async function follow(did: string, sources: string[], failure: string): Promise<boolean> {
    try {
        const page = await submit('post', `${recommendationsHref(did)}/follows`, {
            data: { sources },
            only: ['recommendations'],
        });
        const failed = page.flash.followed?.failed ?? [];
        if (failed.length) toast.error(`Couldn’t follow ${failed.join(', ')}. Try again.`);
        return true;
    } catch (error) {
        toast.error(describeMutationError(error, failure));
        return false;
    }
}

function listTitle(recommendations: Recommendations): string {
    return recommendations.name ?? `${recommendations.displayName || `@${recommendations.handle}`}’s Recommendations`;
}

function sorted(sources: RecommendedSource[], sort: Sort): RecommendedSource[] {
    switch (sort) {
        case 'title':
            return sources;
        case 'titleReversed':
            return [...sources].reverse();
        case 'lastPost':
            return [...sources].sort((a, b) => (b.lastPublishedAt ?? '').localeCompare(a.lastPublishedAt ?? ''));
        case 'frequency':
            return [...sources].sort((a, b) => frequencyRank(a) - frequencyRank(b));
    }
}

function frequencyRank(source: RecommendedSource): number {
    const rank = FREQUENCY_ORDER.indexOf(source.frequency ?? '');
    return rank < 0 ? FREQUENCY_ORDER.length : rank;
}

function sample(did: string): Recommendations {
    return {
        did,
        handle: 'reader.example',
        displayName: 'A reader',
        sources: ['A sample source', 'Another sample source', 'A third sample source'].map((title) => ({
            key: title,
            kind: 'rss',
            title,
            siteUrl: 'https://example.com',
            frequency: 'weekly',
            totalEntries: 12,
            lastPublishedAt: '2026-01-01T00:00:00Z',
            following: false,
        })),
    };
}
