import { Dialog } from '@base-ui/react/dialog';
import { Drawer } from '@base-ui/react/drawer';
import { router } from '@inertiajs/react';
import { useDeferredValue, useId, useRef, useState } from 'react';
import { toast } from 'sonner';

import { CheckIcon, CloseIcon, CopyIcon, ExternalLinkIcon, EyeIcon, LockIcon, PenIcon } from '@/components/icons';
import { RecommendationsHeader } from '@/components/recommendations-header';
import { EmptyState } from '@/components/status-state';
import { AddSourceActions, SheetDrawer } from '@/components/add-source-dialog';
import { Button } from '@/components/ui/button';
import { CheckboxRow } from '@/components/ui/checkbox';
import { DialogPanel } from '@/components/ui/dialog';
import { DrawerContent, DrawerFooter } from '@/components/ui/drawer';
import { FactCard, FactCards } from '@/components/ui/fact-card';
import { Input } from '@/components/ui/input';
import { InputGroup, InputGroupButton, InputGroupInput } from '@/components/ui/input-group';
import { Link } from '@/components/ui/link';
import { Skeleton } from '@/components/ui/skeleton';
import { SlotStrip } from '@/components/ui/slot-strip';
import { ToastAction } from '@/components/ui/sonner';
import { SourceIcon } from '@/components/ui/source-icon';
import { Switch, SwitchLabel } from '@/components/ui/switch';
import { Textarea } from '@/components/ui/textarea';
import { Tooltip, TooltipContent, TooltipProvider, TooltipTrigger } from '@/components/ui/tooltip';
import { VeiledField } from '@/components/ui/veiled-field';
import { Frame } from '@/design/frame';
import { Text } from '@/design/text';
import { useAppProfile } from '@/hooks/use-app-profile';
import { useCopy } from '@/hooks/use-copy';
import type { FeedSource } from '@/hooks/use-sources';
import { classifyMutationError, describeMutationError } from '@/lib/api';
import { submit } from '@/lib/inertia-submit';
import { PATHS, recommendationsHref } from '@/lib/paths';
import { displayURL, feedSite, feedTitle, groupByInitial, initialOf } from '@/lib/source-display';
import type { AppProfile } from '@/types/inertia';

export type RecommendationsDraft = {
    name?: string;
    description?: string;
    selected: string[];
    published: boolean;
};

type Fields = { name: string; description: string; selected: string[] };

type Loaded = { feeds: FeedSource[]; draft: RecommendationsDraft; profile: AppProfile };

const LIMIT = 25;

export function RecommendationsEditor({ feeds, draft }: { feeds?: FeedSource[]; draft?: RecommendationsDraft }) {
    const profile = useAppProfile();
    const loaded = feeds && draft && profile ? { feeds, draft, profile } : undefined;
    return (
        <Skeleton data={loaded} label="Loading your recommendations" sample={SAMPLE}>
            {(ready) => (ready.feeds.length ? <Editor {...ready} /> : <NoSources />)}
        </Skeleton>
    );
}

function NoSources() {
    return (
        <EmptyState
            symbol="streams"
            title="Nothing to recommend yet."
            description="Follow a few feeds first. Then pick the ones you’d like others to find."
            action={<AddSourceActions add="Add a feed" />}
        />
    );
}

function Editor({ feeds, draft, profile }: Loaded) {
    const [fields, setFields] = useState<Fields>({
        name: draft.name ?? '',
        description: draft.description ?? '',
        selected: draft.selected,
    });
    const [saved, setSaved] = useState(false);
    const change = (next: Partial<Fields>) => {
        setFields({ ...fields, ...next });
        setSaved(false);
    };
    const chosen =
        draft.selected.length === fields.selected.length &&
        fields.selected.every((key) => draft.selected.includes(key));
    const dirty = fields.name !== (draft.name ?? '') || fields.description !== (draft.description ?? '') || !chosen;
    const slots = fields.selected.map((key) => {
        const feed = feeds.find((candidate) => candidate.feedUrl === key);
        return { icon: feed?.faviconUrl ?? null, initial: initialOf(feed ? feedTitle(feed) : key) };
    });
    return (
        <Frame gap={{ base: '4xl', sm: '5xl' }}>
            <Frame gap="xl">
                <RecommendationsHeader
                    level="h2"
                    title={listTitle(fields.name, profile)}
                    description={fields.description}
                    did={profile.did}
                    handle={profile.handle}
                    avatar={profile.avatar}
                    identityOnPhones={false}
                    actions={
                        <Frame align="center" direction="row" gap="s">
                            <SaveAction
                                dirty={dirty}
                                draft={draft}
                                fields={fields}
                                onSaved={() => setSaved(true)}
                                saved={saved}
                            />
                            <DetailsSheet fields={fields} onChange={change} profile={profile} />
                        </Frame>
                    }
                />
                <Visibility did={profile.did} published={draft.published} selected={fields.selected.length} />
            </Frame>
            <Frame gap="m">
                <SlotStrip aria-hidden slots={slots} />
                <Picker feeds={feeds} onChange={(selected) => change({ selected })} selected={fields.selected} />
            </Frame>
        </Frame>
    );
}

function listTitle(name: string, profile: AppProfile): string {
    return name.trim() || fallbackTitle(profile);
}

function fallbackTitle(profile: AppProfile): string {
    return `${profile.displayName || `@${profile.handle}`}’s Recommendations`;
}

function Visibility({ did, published, selected }: { did: string; published: boolean; selected: number }) {
    const url = `${window.location.origin}${recommendationsHref(did)}`;
    return (
        <Frame maxWidth="md" width="full">
            {published ? (
                <PublicLink url={url} />
            ) : (
                <VeiledField icon={<CopyIcon size="md" />} value={displayURL(url)}>
                    <LockIcon size="md" tone="subtle" />
                    <Text as="span" size="sm" tone="muted" truncate weight="normal">
                        {selected ? 'Save to publish and get your link' : 'Only you can see this page'}
                    </Text>
                </VeiledField>
            )}
        </Frame>
    );
}

function DetailsSheet({
    fields,
    profile,
    onChange,
}: {
    fields: Fields;
    profile: AppProfile;
    onChange: (next: Partial<Fields>) => void;
}) {
    const [open, setOpen] = useState(false);
    const [name, setName] = useState(fields.name);
    const [description, setDescription] = useState(fields.description);
    const titleId = useId();
    const descriptionId = useId();
    return (
        <SheetDrawer
            onOpenChange={(next) => {
                if (next) {
                    setName(fields.name);
                    setDescription(fields.description);
                }
                setOpen(next);
            }}
            open={open}
            saving={false}
            trigger={
                <Button variant="ghost">
                    <PenIcon /> Edit
                </Button>
            }
        >
            <Frame
                align="center"
                as="header"
                direction="row"
                paddingBottom="s"
                paddingStart="2xl"
                paddingEnd="m"
                paddingTop="s"
                shrink={false}
            >
                <Frame grow minWidth={0}>
                    <Drawer.Title render={<Text as="h2" size="base" truncate weight="medium" />}>
                        Title and description
                    </Drawer.Title>
                </Frame>
                <Drawer.Close render={<Button aria-label="Close" size="icon" variant="quiet" />}>
                    <CloseIcon size="xl" />
                </Drawer.Close>
            </Frame>
            <DrawerContent>
                <Frame gap="2xl" paddingTop="s">
                    <Frame gap="s">
                        <Text as="label" htmlFor={titleId} size="sm" weight="medium">
                            Title
                        </Text>
                        <Input
                            id={titleId}
                            maxLength={64}
                            onChange={(event) => setName(event.target.value)}
                            placeholder={fallbackTitle(profile)}
                            value={name}
                        />
                    </Frame>
                    <Frame gap="s">
                        <Text as="label" htmlFor={descriptionId} size="sm" weight="medium">
                            Description
                        </Text>
                        <Textarea
                            id={descriptionId}
                            maxLength={300}
                            onChange={(event) => setDescription(event.target.value)}
                            placeholder="What these sources have in common, or why you like them"
                            value={description}
                        />
                    </Frame>
                    <DrawerFooter>
                        <Button
                            onClick={() => {
                                onChange({ name: name.trim(), description: description.trim() });
                                setOpen(false);
                            }}
                            size="lg"
                        >
                            Done
                        </Button>
                    </DrawerFooter>
                </Frame>
            </DrawerContent>
        </SheetDrawer>
    );
}

function PublicLink({ url }: { url: string }) {
    const { copied, copy } = useCopy(url, COPY_LINK_FAILURE);
    return (
        <TooltipProvider>
            <InputGroup>
                <InputGroupInput
                    aria-label="Public link"
                    onFocus={(event) => event.target.select()}
                    readOnly
                    value={displayURL(url)}
                />
                <Tooltip>
                    <TooltipTrigger
                        render={
                            <InputGroupButton
                                aria-label="Open public page"
                                nativeButton={false}
                                render={<Link href={url} target="_blank" variant="plain" />}
                            />
                        }
                    >
                        <ExternalLinkIcon size="md" />
                    </TooltipTrigger>
                    <TooltipContent>Open public page</TooltipContent>
                </Tooltip>
                <Tooltip>
                    <TooltipTrigger
                        render={
                            <InputGroupButton
                                aria-label={copied ? 'Link copied' : 'Copy link'}
                                onClick={copy}
                                tone={copied ? 'success' : undefined}
                            />
                        }
                    >
                        {copied ? <CheckIcon size="md" /> : <CopyIcon size="md" />}
                    </TooltipTrigger>
                    <TooltipContent>{copied ? 'Link copied' : 'Copy link'}</TooltipContent>
                </Tooltip>
            </InputGroup>
        </TooltipProvider>
    );
}

const COPY_LINK_FAILURE = {
    title: 'Couldn’t copy the link',
    description: 'Select the link and copy it manually.',
};

function Picker({
    feeds,
    selected,
    onChange,
}: {
    feeds: FeedSource[];
    selected: string[];
    onChange: (selected: string[]) => void;
}) {
    const [query, setQuery] = useState('');
    const [onlySelected, setOnlySelected] = useState(false);
    const search = useDeferredValue(query.trim().toLowerCase());
    const filtering = onlySelected && selected.length > 0;
    const shown = feeds.filter(
        (feed) =>
            (!filtering || selected.includes(feed.feedUrl)) &&
            (!search || `${feedTitle(feed)} ${feedSite(feed)}`.toLowerCase().includes(search)),
    );
    return (
        <Frame gap="3xl">
            <Frame gap={{ base: 'xl', sm: '2xl' }}>
                <Frame gap="2xs">
                    <Frame
                        align="center"
                        direction="row"
                        gap="l"
                        justify="between"
                        minHeight={{ base: 'touch', sm: 0 }}
                    >
                        <Text as="h2" aria-live="polite" size="sm" tone="subtle">
                            <Text as="span" tone="foreground" weight="medium">
                                {selected.length} of {LIMIT}
                            </Text>{' '}
                            <Text as="span" display={{ base: 'none', sm: 'inline' }}>
                                sources{' '}
                            </Text>
                            selected
                        </Text>
                        <SwitchLabel>
                            <Frame align="center" as="span" direction="row" gap="m">
                                <Text as="span" size="sm" tone="muted">
                                    Show only selected
                                </Text>
                                <Switch
                                    checked={filtering}
                                    disabled={!selected.length}
                                    onCheckedChange={setOnlySelected}
                                />
                            </Frame>
                        </SwitchLabel>
                    </Frame>
                    <Text size="sm" tone="muted" wrap="balance">
                        Select sources for others to find and follow. The rest stay private.
                    </Text>
                </Frame>
                <Input
                    aria-label="Search your sources"
                    onChange={(event) => setQuery(event.target.value)}
                    placeholder="Search your sources"
                    type="search"
                    value={query}
                />
            </Frame>
            <SourceChoices feeds={shown} onChange={onChange} selected={selected} />
        </Frame>
    );
}

function SourceChoices({
    feeds,
    selected,
    onChange,
}: {
    feeds: FeedSource[];
    selected: string[];
    onChange: (selected: string[]) => void;
}) {
    if (!feeds.length) {
        return (
            <Text align="center" tone="muted">
                No sources match.
            </Text>
        );
    }
    const full = selected.length >= LIMIT;
    return (
        <Frame gap={{ base: '4xl', sm: '5xl' }}>
            {groupByInitial(feeds, feedTitle).map(({ initial, items }) => (
                <Frame as="section" aria-label={initial} gap={{ base: 'm', sm: 'xl' }} key={initial}>
                    <Text as="h3" size="sm" tone="subtle" weight="medium">
                        {initial}
                    </Text>
                    <Frame gap={{ base: '2xl', sm: '3xl' }}>
                        {items.map((feed) => {
                            const checked = selected.includes(feed.feedUrl);
                            return (
                                <CheckboxRow
                                    checked={checked}
                                    disabled={full && !checked}
                                    key={feed.rkey}
                                    onCheckedChange={(next) =>
                                        onChange(
                                            next
                                                ? [...selected, feed.feedUrl]
                                                : selected.filter((key) => key !== feed.feedUrl),
                                        )
                                    }
                                >
                                    <SourceChoice feed={feed} />
                                </CheckboxRow>
                            );
                        })}
                    </Frame>
                </Frame>
            ))}
        </Frame>
    );
}

function SourceChoice({ feed }: { feed: FeedSource }) {
    return (
        <Frame as="span" gap="s">
            <Text as="span" display="block" size="lg" truncate weight="medium">
                {feedTitle(feed)}
            </Text>
            <Text as="span" size="sm" tone="subtle">
                <Frame align="center" as="span" direction="row" gap="s" minWidth={0}>
                    <SourceIcon src={feed.faviconUrl} />
                    <Text as="span" truncate>
                        {displayURL(feedSite(feed))}
                    </Text>
                </Frame>
            </Text>
        </Frame>
    );
}

function SaveAction({
    draft,
    fields,
    dirty,
    saved,
    onSaved,
}: {
    draft: RecommendationsDraft;
    fields: Fields;
    dirty: boolean;
    saved: boolean;
    onSaved: () => void;
}) {
    const [busy, setBusy] = useState(false);
    const [confirming, setConfirming] = useState(false);
    const publishing = !draft.published && fields.selected.length > 0;
    const run = async () => {
        setBusy(true);
        const done = await save(fields);
        setBusy(false);
        setConfirming(false);
        if (done) onSaved();
    };
    return (
        <>
            <Button disabled={!dirty || busy} onClick={() => (publishing ? setConfirming(true) : void run())}>
                {saved && !dirty ? (
                    <>
                        <CheckIcon /> Saved
                    </>
                ) : busy ? (
                    'Saving…'
                ) : draft.published || (dirty && !publishing) ? (
                    'Save'
                ) : (
                    'Save and publish'
                )}
            </Button>
            <PublishDialog
                busy={busy}
                count={fields.selected.length}
                onOpenChange={setConfirming}
                onPublish={run}
                open={confirming}
            />
        </>
    );
}

function PublishDialog({
    open,
    busy,
    count,
    onOpenChange,
    onPublish,
}: {
    open: boolean;
    busy: boolean;
    count: number;
    onOpenChange: (open: boolean) => void;
    onPublish: () => void;
}) {
    const cancel = useRef<HTMLButtonElement>(null);
    return (
        <Dialog.Root
            open={open}
            onOpenChange={(next, details) => {
                if (busy) details.cancel();
                else onOpenChange(next);
            }}
        >
            <DialogPanel
                size="md"
                initialFocus={cancel}
                title="Publish your Recommendations?"
                buttons={
                    <>
                        <Dialog.Close disabled={busy} ref={cancel} render={<Button variant="ghost" />}>
                            Cancel
                        </Dialog.Close>
                        <Button disabled={busy} onClick={onPublish}>
                            {busy ? 'Publishing…' : 'Publish'}
                        </Button>
                    </>
                }
            >
                <FactCards>
                    <FactCard icon={<EyeIcon size="md" />} title="Anyone with the link can see this page" tone="blue">
                        Your title, description, handle and the {count === 1 ? 'source' : `${count} sources`} you
                        selected.
                    </FactCard>
                    <FactCard icon={<LockIcon size="md" />} title="Nothing else is listed">
                        Your other sources stay off this page. Take it offline by clearing every selection and saving.
                    </FactCard>
                </FactCards>
            </DialogPanel>
        </Dialog.Root>
    );
}

async function save(fields: Fields): Promise<boolean> {
    try {
        await submit('put', PATHS.recommendations, {
            data: { name: fields.name.trim(), description: fields.description.trim(), sources: fields.selected },
            only: ['recommendations'],
        });
        return true;
    } catch (error) {
        const message = describeMutationError(error, 'Couldn’t save your Recommendations. Try again.');
        if (classifyMutationError(error) === 'reauth') {
            toast.error(message, {
                id: SIGN_IN_AGAIN,
                duration: Infinity,
                action: (
                    <ToastAction id={SIGN_IN_AGAIN} onClick={() => router.post(PATHS.oauthLogout)}>
                        Sign in again
                    </ToastAction>
                ),
            });
        } else {
            toast.error(message);
        }
        return false;
    }
}

const SIGN_IN_AGAIN = 'recommendations-sign-in-again';

const SAMPLE: Loaded = {
    feeds: ['Example Publication', 'Another Example Journal', 'Sample Weekly'].map((title, index) => ({
        rkey: `${index}`,
        title,
        feedUrl: `https://example.com/${index}.xml`,
        siteUrl: 'https://example.com',
        primary: false,
        fetchStatus: 'ready',
    })),
    draft: { selected: [], published: false },
    profile: {
        did: 'did:plc:sample',
        handle: 'reader.example',
        displayName: null,
        avatar: null,
        isAdmin: false,
        feedbackEnabled: false,
        newsletterAddress: null,
    },
};
