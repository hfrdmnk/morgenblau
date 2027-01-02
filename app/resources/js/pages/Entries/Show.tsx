import { useEffect, useEffectEvent, useRef, useState, type MouseEvent, type ReactNode, type RefObject } from 'react';
import { createPortal } from 'react-dom';

import { BackLink } from '@/components/back-link';
import { NewsletterImages } from '@/components/newsletter-images';
import { PostBody } from '@/components/post-body';
import { ReaderEnd } from '@/components/reader-end';
import { ReaderNotice } from '@/components/reader-notice';
import { ReaderRail } from '@/components/reader-rail';
import { AppHeaderBar } from '@/components/ui/app-chrome';
import { Skeleton } from '@/components/ui/skeleton';
import { Button } from '@/components/ui/button';
import { Link } from '@/components/ui/link';
import { VideoEmbed, VideoPlayer } from '@/components/ui/video';
import { Frame } from '@/design/frame';
import { Text } from '@/design/text';
import { useAppLocation, useNavigationState, useSearch } from '@/hooks/use-app-location';
import { useDocumentTitle } from '@/hooks/use-document-title';
import { useCommands } from '@/hooks/use-commands';
import { copyLink } from '@/hooks/use-copy';
import { useEntrySave, useSaveState } from '@/hooks/use-entry-save';
import { useEntryOpen } from '@/hooks/use-entry-open';
import { useEntrySteps } from '@/hooks/use-entry-steps';
import { useModeShortcuts, useShortcuts } from '@/hooks/use-shortcuts';
import { ACTIONS, CommandProblem, copied, openInTab, type Command } from '@/lib/commands';
import { entryHref, pageAt, PATHS, readerBack, readerSourceHref } from '@/lib/paths';
import type { EntrySave } from '@/lib/entry-save';
import {
    allowRemoteImages,
    httpURL,
    loadFullArticle,
    readerBody,
    readerMetadata,
    shownEntry,
    sourceActionLabel,
    youtubeID,
    type ReaderEntry,
} from '@/lib/reader';
import { announceRemove, announceSave } from '@/lib/save-announce';

type EntryProps = { slug: string; entry?: ReaderEntry | null };

export default function Entry({ slug, entry }: EntryProps) {
    const from = new URLSearchParams(useSearch()).get('from');
    const back = useReaderBack(slug, from);
    useModeShortcuts();
    const steps = useEntrySteps(slug, from);
    useShortcuts({ Escape: back.go });
    const navigation: Command[] = [
        { id: 'entry:previous', group: ACTIONS, label: 'Previous post', shortcut: 'ArrowLeft', run: steps.previous },
        { id: 'entry:next', group: ACTIONS, label: 'Next post', shortcut: 'ArrowRight', run: steps.next },
        { id: 'entry:back', group: ACTIONS, label: back.label, shortcut: 'Escape', run: back.go },
    ];

    const [articleView, setArticleView] = useState<HTMLElement | null>(null);
    const header = useRef<HTMLElement>(null);
    const tucked = useTuckOnScroll(header);

    return (
        <Frame background="background" minHeight="screen">
            <AppHeaderBar data-fade="long" data-tucked={tucked || undefined} ref={header}>
                <BackLink
                    href={back.href}
                    keyShortcut="Escape"
                    label={back.label}
                    title={back.title}
                    onClick={(event) => inThisTab(event, back.go)}
                />
                <Frame
                    align="center"
                    colStart={2}
                    direction="row"
                    justifySelf={{ base: 'end', md: 'center' }}
                    minHeight="touch"
                    ref={setArticleView}
                    rowStart={1}
                />
            </AppHeaderBar>
            <Frame
                alignSelf="center"
                as="main"
                id="reader"
                maxWidth="3xl"
                paddingBottom="8xl"
                paddingTop={{ base: '4xl', sm: '5xl' }}
                paddingX={{ base: 'xl', sm: '3xl' }}
                width="full"
            >
                <EntryLoader articleView={articleView} entry={entry} key={slug} navigation={navigation} slug={slug} />
            </Frame>
        </Frame>
    );
}

type ReaderBack = { href: string; label: string; title?: string; go: () => void };

function useReaderBack(slug: string, from: string | null): ReaderBack {
    const [, navigate] = useAppLocation();
    const followed = useNavigationState()?.followed;
    if (followed?.to === slug)
        return {
            href: entryHref(followed.from, from ?? ''),
            label: `Back to ${followed.title || 'post'}`,
            title: followed.title || undefined,
            go: () => window.history.back(),
        };
    const back = readerBack(from);
    return { ...back, go: () => navigate(back.href) };
}

function inThisTab(event: MouseEvent, go: () => void) {
    if (event.metaKey || event.ctrlKey || event.shiftKey || event.altKey) return;
    event.preventDefault();
    go();
}

const TUCK_TOLERANCE = 8;

function useTuckOnScroll(header: RefObject<HTMLElement | null>): boolean {
    const [tucked, setTucked] = useState(false);
    useEffect(() => {
        let last = window.scrollY;
        const update = () => {
            const y = window.scrollY;
            if (Math.abs(y - last) < TUCK_TOLERANCE) return;
            setTucked(y > Math.max(last, header.current!.offsetHeight));
            last = y;
        };
        window.addEventListener('scroll', update, { passive: true });
        return () => window.removeEventListener('scroll', update);
    }, [header]);
    return tucked;
}

function EntryLoader({
    slug,
    entry,
    navigation,
    articleView,
}: {
    slug: string;
    entry: ReaderEntry | null | undefined;
    navigation: Command[];
    articleView: HTMLElement | null;
}) {
    const loaded = entry === null || entry?.entrySlug === slug ? entry : undefined;
    useDocumentTitle(loaded ? entryTitle(loaded) : 'Reader');
    return (
        <Skeleton
            data={loaded}
            error={loaded === null ? <EntryUnavailable /> : undefined}
            label="Loading post"
            sample={SAMPLE_ENTRY}
        >
            {(item) => (
                <Reader
                    articleView={item === SAMPLE_ENTRY ? null : articleView}
                    initialEntry={item}
                    live={item !== SAMPLE_ENTRY}
                    navigation={navigation}
                />
            )}
        </Skeleton>
    );
}

const SAMPLE_PARAGRAPH =
    'A paragraph of sample text that stands in for the entry while it loads. It runs across several lines, about as long as a paragraph in a typical post, so the skeleton fills the column the way the article will.';

const SAMPLE_ENTRY: ReaderEntry = {
    entrySlug: 'sample',
    title: 'A sample headline about as long as most entries have',
    contentType: 'blogpost',
    publishedAt: '2026-01-01T00:00:00Z',
    body: `<p>${SAMPLE_PARAGRAPH}</p>`.repeat(3),
    source: { title: 'Example Publication', siteUrl: 'https://example.com' },
};

function EntryUnavailable() {
    return (
        <Frame align="start" gap="l" role="alert">
            <Text as="h1" size="3xl" tracking="tight" weight="medium">
                Post unavailable
            </Text>
            <Text tone="muted">It may have been removed, or its source is no longer in your digest.</Text>
        </Frame>
    );
}

function Reader({
    initialEntry,
    live,
    navigation,
    articleView,
}: {
    initialEntry: ReaderEntry;
    live: boolean;
    navigation: Command[];
    articleView: HTMLElement | null;
}) {
    const [entry, setEntry] = useState(initialEntry);
    const [full, setFull] = useState(Boolean(initialEntry.article?.preferred));
    const [pending, setPending] = useState(live && Boolean(initialEntry.article?.check));
    const [notice, setNotice] = useState('');
    const save = useEntrySave(initialEntry);
    useEntryOpen(initialEntry, live);

    const checkArticle = useEffectEvent(() => {
        if (!pending) return;
        void loadFullArticle(entry).then((result) => {
            if ('entry' in result) {
                setEntry(result.entry);
                setFull(Boolean(result.entry.article?.preferred));
            }
            setPending(false);
        });
    });
    useEffect(() => checkArticle(), []);

    async function showFull() {
        setNotice('');
        setFull(true);
        if (entry.article?.body) return;
        setPending(true);
        const result = await loadFullArticle(entry);
        setPending(false);
        if ('entry' in result) {
            setEntry(result.entry);
        } else {
            setFull(false);
            setNotice(result.notice);
        }
    }

    function showFeed() {
        setNotice('');
        setFull(false);
    }

    return (
        <Frame aria-labelledby="entry-title" as="article">
            <ArticleViewSlot entry={entry} target={articleView}>
                <ArticleViewChoice full={full} onFull={() => void showFull()} onFeed={showFeed} pending={pending} />
            </ArticleViewSlot>
            <ReaderHeader entry={entry} />
            <ReaderMedia entry={entry} onChange={setEntry} />
            <ArticleText entry={shownEntry(entry, full)} notice={notice} pending={pending} />
            <ReaderEnd save={save} />
            <ReaderRail entry={entry} save={save} />
            {live ? <ReaderCommands entry={entry} navigation={navigation} onChange={setEntry} save={save} /> : null}
        </Frame>
    );
}

function ArticleViewSlot({
    entry,
    target,
    children,
}: {
    entry: ReaderEntry;
    target: HTMLElement | null;
    children: ReactNode;
}) {
    if (!target || !entry.article) return null;
    return createPortal(children, target);
}

function ArticleText({ entry, pending, notice }: { entry: ReaderEntry; pending: boolean; notice: string }) {
    return (
        <>
            <Skeleton data={pending ? null : entry} label="Loading the full article" sample={entry}>
                {(ready) => <ReaderBody entry={ready} />}
            </Skeleton>
            <Frame paddingTop={notice ? '5xl' : undefined}>
                <ReaderNotice notice={notice} />
            </Frame>
        </>
    );
}

function ArticleViewChoice({
    full,
    pending,
    onFeed,
    onFull,
}: {
    full: boolean;
    pending: boolean;
    onFeed: () => void;
    onFull: () => void;
}) {
    return (
        <Frame align="center" aria-label="Article view" direction="row" gap="2xl" role="group">
            <Button aria-pressed={!full} onClick={onFeed} size="bare" variant="nav">
                Feed
            </Button>
            <Button aria-busy={pending} aria-pressed={full} onClick={onFull} size="bare" variant="nav">
                Full article
            </Button>
        </Frame>
    );
}

function ReaderCommands({
    entry,
    save,
    navigation,
    onChange,
}: {
    entry: ReaderEntry;
    save: EntrySave | null;
    navigation: Command[];
    onChange: (entry: ReaderEntry) => void;
}) {
    const [, navigate] = useAppLocation();
    const sourceLink = readerSourceHref(entry.source);
    const original = httpURL(entry.url);
    useShortcuts(original ? { o: () => openInTab(original), c: () => copyLink(original) } : {});
    useCommands([
        ...originalCommands(entry),
        ...(sourceLink
            ? [
                  {
                      id: 'entry:source',
                      group: ACTIONS,
                      label: `Go to ${sourceTitle(entry)}`,
                      run: () => navigate(sourceLink),
                  },
              ]
            : []),
        ...imageCommands(entry, onChange),
        ...navigation,
    ]);
    return save ? <SaveCommands save={save} /> : null;
}

function originalCommands(entry: ReaderEntry): Command[] {
    const original = httpURL(entry.url);
    if (!original) return [];
    return [
        {
            id: 'entry:original',
            group: ACTIONS,
            label: sourceActionLabel(entry),
            shortcut: 'o',
            run: () => openInTab(original),
        },
        {
            id: 'entry:copy-link',
            group: ACTIONS,
            label: 'Copy link to original',
            shortcut: 'c',
            run: () => copied(original, 'Link copied'),
        },
    ];
}

function imageCommands(entry: ReaderEntry, onChange: (entry: ReaderEntry) => void): Command[] {
    const { newsletter } = entry;
    if (!newsletter?.hasBlockedRemoteImages || newsletter.remoteImagesAllowed) return [];
    return [
        {
            id: 'entry:images',
            group: ACTIONS,
            label: 'Load remote images',
            detail: 'This message only',
            run: async () => onChange(await allowRemoteImages(newsletter)),
        },
    ];
}

function SaveCommands({ save }: { save: EntrySave }) {
    const { saved, tags } = useSaveState(save);
    useShortcuts({
        s: () => {
            if (saved) return announceRemove(save, tags);
            save.save();
            announceSave(save);
        },
    });
    useCommands([
        {
            id: 'entry:save',
            group: ACTIONS,
            label: 'Saved to Library',
            keywords: ['save', 'bookmark', 'library', 'remove'],
            shortcut: 's',
            toggle: {
                on: saved,
                set: (on) => {
                    if (!on) return applied(announceRemove(save, tags));
                    const saving = save.save();
                    announceSave(save);
                    return applied(saving);
                },
            },
        },
        {
            id: 'entry:tags',
            group: ACTIONS,
            label: 'Edit tags',
            detail: tags.join(', '),
            step: {
                kind: 'tags',
                title: 'Tags',
                tags,
                suggestionsPath: PATHS.saveTags,
                save: (next) => applied(save.setTags(next)),
            },
        },
    ]);
    return null;
}

async function applied(change: Promise<boolean>) {
    if (!(await change)) throw new CommandProblem('');
}

function ReaderMedia({ entry, onChange }: { entry: ReaderEntry; onChange: (entry: ReaderEntry) => void }) {
    if (entry.newsletter) return <NewsletterImages newsletter={entry.newsletter} onChange={onChange} />;
    return entry.contentType === 'video' ? <EntryVideo entry={entry} /> : null;
}

function EntryVideo({ entry }: { entry: ReaderEntry }) {
    const youtube = youtubeID(entry.url);
    const title = entry.title || 'Video';
    if (youtube) return <ReaderYouTube title={title} videoID={youtube} />;
    return <ReaderVideo video={readerMetadata(entry.metadata).video} title={title} />;
}

function ReaderYouTube({ videoID, title }: { videoID: string; title: string }) {
    return (
        <Frame paddingBottom="4xl">
            <VideoEmbed
                src={`https://www.youtube-nocookie.com/embed/${videoID}?playsinline=1`}
                title={title}
                allow="accelerometer; autoplay; encrypted-media; gyroscope; picture-in-picture; fullscreen"
                allowFullScreen
                referrerPolicy="strict-origin-when-cross-origin"
            />
        </Frame>
    );
}

function ReaderBody({ entry }: { entry: ReaderEntry }) {
    const [, navigate] = useAppLocation();
    const from = new URLSearchParams(useSearch()).get('from') ?? '';
    const body = readerBody(entry, from);

    function openInReader(event: MouseEvent) {
        const href = (event.target as Element).closest('a')?.getAttribute('href') ?? '';
        const to = pageAt(href.split('?')[0])?.params.slug;
        if (!to) return;
        inThisTab(event, () =>
            navigate(href, { state: { followed: { from: entry.entrySlug, title: entry.title, to } } }),
        );
    }

    if (body.trim()) return <PostBody html={body} onClick={openInReader} />;
    if (entry.contentType === 'video') return null;
    return (
        <Text tone="muted">
            {httpURL(entry.url)
                ? 'This post has no text to show here. Open the original to read it.'
                : 'This post has no text.'}
        </Text>
    );
}

function sourceTitle(entry: ReaderEntry): string {
    const url = httpURL(entry.source.siteUrl) || httpURL(entry.source.feedUrl);
    return entry.source.title || (url ? new URL(url).hostname : 'Unknown source');
}

function entryTitle(entry: ReaderEntry): string {
    return entry.title || (entry.contentType === 'microblog' ? `Post from ${sourceTitle(entry)}` : 'Untitled');
}

function ReaderHeader({ entry }: { entry: ReaderEntry }) {
    const source = sourceTitle(entry);
    const { author } = readerMetadata(entry.metadata);
    const date = new Date(entry.publishedAt);
    const labels: Record<string, string> = { newsletter: ' · Newsletter', video: ' · Video', microblog: ' · Post' };
    return (
        <Frame as="header" gap="l" paddingBottom="4xl">
            <Text size="sm" tone="muted">
                <SourceLink entry={entry}>{source}</SourceLink>
                {labels[entry.contentType]}
            </Text>
            <Text as="h1" break="words" id="entry-title" size="3xl" tracking="tight" weight="medium" wrap="balance">
                {entryTitle(entry)}
            </Text>
            <Frame direction="row" gapX="m" gapY="2xs" wrap>
                {author ? (
                    <Text as="span" size="sm" tone="subtle">
                        {author}
                    </Text>
                ) : null}
                {!Number.isNaN(date.getTime()) ? (
                    <Text as="time" dateTime={entry.publishedAt} size="sm" tone="subtle">
                        {date.toLocaleDateString(undefined, { day: 'numeric', month: 'long', year: 'numeric' })}
                    </Text>
                ) : null}
            </Frame>
        </Frame>
    );
}

function SourceLink({ entry, children }: { entry: ReaderEntry; children: string }) {
    const href = readerSourceHref(entry.source);
    if (!href) return children;
    return (
        <Link href={href} variant="quiet">
            {children}
        </Link>
    );
}

function ReaderVideo({ video, title }: { video?: { url: string; type: string }; title: string }) {
    if (video) {
        return (
            <Frame paddingBottom="4xl">
                <VideoPlayer aria-label={title} controls preload="none">
                    <source src={video.url} type={video.type} />
                    <Text>Your browser can’t play this video. Watch it at the source.</Text>
                </VideoPlayer>
            </Frame>
        );
    }
    return (
        <Frame paddingBottom="4xl">
            <Text tone="muted">This video is available at its original source.</Text>
        </Frame>
    );
}
