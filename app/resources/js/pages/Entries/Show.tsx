import { useEffect, useEffectEvent, useState } from 'react';

import { BackLink } from '@/components/back-link';
import { NewsletterImages } from '@/components/newsletter-images';
import { ReaderEnd } from '@/components/reader-end';
import { ReaderNotice } from '@/components/reader-notice';
import { ReaderRail } from '@/components/reader-rail';
import { ReaderYouTube } from '@/components/reader-youtube';
import { Skeleton } from '@/components/ui/skeleton';
import { Button } from '@/components/ui/button';
import { Link } from '@/components/ui/link';
import { ReaderBody as ArticleBody } from '@/components/ui/reader-body';
import { VideoPlayer } from '@/components/ui/video';
import { Frame } from '@/design/frame';
import { Text } from '@/design/text';
import { useAppLocation, useSearch } from '@/hooks/use-app-location';
import { useDocumentTitle } from '@/hooks/use-document-title';
import { useCommands } from '@/hooks/use-commands';
import { copyLink } from '@/hooks/use-copy';
import { useEntrySave, useSaveState } from '@/hooks/use-entry-save';
import { useEntryOpen } from '@/hooks/use-entry-open';
import { useEntrySteps } from '@/hooks/use-entry-steps';
import { useReaderFont } from '@/hooks/use-reader-font';
import { useModeShortcuts, useShortcuts } from '@/hooks/use-shortcuts';
import { ACTIONS, CommandProblem, copied, openInTab, type Command } from '@/lib/commands';
import { submit } from '@/lib/inertia-submit';
import { PATHS, readerBack, readerSourceHref } from '@/lib/paths';
import type { EntrySave } from '@/lib/entry-save';
import {
    allowRemoteImages,
    hasNewReaderContent,
    httpURL,
    readerBody,
    readerMetadata,
    sourceActionLabel,
    youtubeID,
    type ReaderEntry,
} from '@/lib/reader';
import { announceRemove, announceSave } from '@/lib/save-announce';
import type { Transcript } from '@/lib/transcript';

type EntryProps = { slug: string; entry?: ReaderEntry | null; transcript?: Transcript };

export default function Entry({ slug, entry, transcript }: EntryProps) {
    const from = new URLSearchParams(useSearch()).get('from');
    const { href: back, label: backLabel } = readerBack(from);
    const [, navigate] = useAppLocation();
    useModeShortcuts();
    const steps = useEntrySteps(slug, from);
    useShortcuts({ Escape: () => navigate(back) });
    const navigation: Command[] = [
        { id: 'entry:previous', group: ACTIONS, label: 'Previous post', shortcut: 'ArrowLeft', run: steps.previous },
        { id: 'entry:next', group: ACTIONS, label: 'Next post', shortcut: 'ArrowRight', run: steps.next },
        { id: 'entry:back', group: ACTIONS, label: backLabel, shortcut: 'Escape', run: () => navigate(back) },
    ];

    return (
        <Frame align="center" background="background" minHeight="screen">
            <Frame
                align="start"
                aria-label="Reader"
                as="nav"
                maxWidth="3xl"
                paddingTop={{ base: '2xl', sm: '4xl' }}
                paddingX={{ base: 'xl', sm: '3xl' }}
                width="full"
            >
                <BackLink href={back} keyShortcut="Escape" label={backLabel} />
            </Frame>
            <Frame
                as="main"
                id="reader"
                maxWidth="3xl"
                paddingBottom="8xl"
                paddingTop={{ base: '5xl', sm: '6xl' }}
                paddingX={{ base: 'xl', sm: '3xl' }}
                width="full"
            >
                <EntryLoader entry={entry} key={slug} navigation={navigation} slug={slug} transcript={transcript} />
            </Frame>
        </Frame>
    );
}

function canExtractArticle(entry: ReaderEntry): boolean {
    return entry.contentType === 'blogpost' && Boolean(httpURL(entry.url));
}

function EntryLoader({
    slug,
    entry,
    navigation,
    transcript,
}: {
    slug: string;
    entry: ReaderEntry | null | undefined;
    navigation: Command[];
    transcript?: Transcript;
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
                    initialEntry={item}
                    live={item !== SAMPLE_ENTRY}
                    navigation={navigation}
                    transcript={transcript}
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
    transcript,
}: {
    initialEntry: ReaderEntry;
    live: boolean;
    navigation: Command[];
    transcript?: Transcript;
}) {
    const [entry, setEntry] = useState(initialEntry);
    const save = useEntrySave(initialEntry);
    useEntryOpen(initialEntry, live);
    return (
        <Frame aria-labelledby="entry-title" as="article">
            <ReaderHeader entry={entry} />
            <ReaderMedia entry={entry} onChange={setEntry} transcript={transcript} />
            <ReaderBody entry={entry} />
            {canExtractArticle(entry) ? <ArticleExtraction entry={entry} live={live} onChange={setEntry} /> : null}
            <ReaderEnd save={save} />
            <ReaderRail entry={entry} save={save} />
            {live ? <ReaderCommands entry={entry} navigation={navigation} onChange={setEntry} save={save} /> : null}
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

function ReaderMedia({
    entry,
    onChange,
    transcript,
}: {
    entry: ReaderEntry;
    onChange: (entry: ReaderEntry) => void;
    transcript?: Transcript;
}) {
    if (entry.newsletter) return <NewsletterImages newsletter={entry.newsletter} onChange={onChange} />;
    return entry.contentType === 'video' ? <EntryVideo entry={entry} transcript={transcript} /> : null;
}

function EntryVideo({ entry, transcript }: { entry: ReaderEntry; transcript?: Transcript }) {
    const youtube = youtubeID(entry.url);
    const title = entry.title || 'Video';
    if (youtube) return <ReaderYouTube title={title} transcript={transcript} videoID={youtube} />;
    return <ReaderVideo video={readerMetadata(entry.metadata).video} title={title} />;
}

const EXTRACTION_FAILED = 'Morgenblau couldn’t load the full article. Try again or open the original.';
const NOTHING_MORE = 'Morgenblau couldn’t find more of this article. Read the original or try again.';

async function fullArticle(slug: string): Promise<ReaderEntry | null> {
    const page = await submit('post', `${PATHS.entry}/${encodeURIComponent(slug)}/extract`, { only: ['entry'] });
    return (page.props.entry as ReaderEntry | null | undefined) ?? null;
}

function ArticleExtraction({
    entry,
    live,
    onChange,
}: {
    entry: ReaderEntry;
    live: boolean;
    onChange: (entry: ReaderEntry) => void;
}) {
    const needsArticle = live && !entry.body?.trim();
    const [extracted, setExtracted] = useState(false);
    const [pending, setPending] = useState(needsArticle);
    const [notice, setNotice] = useState('');

    function request(automatic: boolean) {
        fullArticle(entry.entrySlug)
            .then(
                (updated) => {
                    if (updated && hasNewReaderContent(entry.body, updated.body)) {
                        onChange(updated);
                        setExtracted(true);
                    } else {
                        setNotice(automatic ? EXTRACTION_FAILED : NOTHING_MORE);
                    }
                },
                () => setNotice(EXTRACTION_FAILED),
            )
            .finally(() => setPending(false));
    }

    function extract() {
        setPending(true);
        setNotice('');
        request(false);
    }

    const extractEmptyArticle = useEffectEvent(() => {
        if (needsArticle) request(true);
    });
    useEffect(() => extractEmptyArticle(), []);

    return (
        <Frame gap="xl">
            {extracted ? null : <ExtractPrompt onExtract={extract} pending={pending} />}
            <ReaderNotice notice={notice} />
        </Frame>
    );
}

function ExtractPrompt({ pending, onExtract }: { pending: boolean; onExtract: () => void }) {
    return (
        <Frame paddingTop="5xl">
            <Text size="sm" tone="muted">
                Only seeing part of the article?{' '}
                <Button disabled={pending} onClick={onExtract} size="bare" variant="link">
                    {pending ? 'Loading the full article…' : 'Load the full article'}
                </Button>
            </Text>
        </Frame>
    );
}

function ReaderBody({ entry }: { entry: ReaderEntry }) {
    const [font] = useReaderFont();
    const body = readerBody(entry);
    if (body.trim()) return <ArticleBody data-font={font} dangerouslySetInnerHTML={{ __html: body }} />;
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
