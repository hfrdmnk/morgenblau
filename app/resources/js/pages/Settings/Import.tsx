import { Dialog } from '@base-ui/react/dialog';
import { router, usePoll } from '@inertiajs/react';
import { useEffect, useRef } from 'react';

import { AlertIcon, CheckIcon, ShieldIcon, UploadIcon } from '@/components/icons';
import { ImportHint, SourcesHint } from '@/components/storage-hint';
import { Accordion, AccordionContent, AccordionItem, AccordionTrigger } from '@/components/ui/accordion';
import { BulletItem, BulletList } from '@/components/ui/bullet-list';
import { Button } from '@/components/ui/button';
import { DialogBackdrop, DialogPopup } from '@/components/ui/dialog';
import { Link } from '@/components/ui/link';
import { ProgressBar } from '@/components/ui/progress-bar';
import { Frame } from '@/design/frame';
import { Text } from '@/design/text';
import { useDocumentTitle } from '@/hooks/use-document-title';
import { useSourceImport, type ImportState } from '@/hooks/use-source-import';
import type { FeedSource } from '@/hooks/use-sources';
import { DataSettings } from '@/layouts/data-settings';
import { PATHS } from '@/lib/paths';
import {
    LIST_NAMES,
    type ImportOutcome,
    type ImportPlan,
    type ImportSource,
    type ListProvider,
    type PrivateList,
} from '@/lib/source-import';

type ImportProps = {
    feeds?: FeedSource[];
    pendingFetches: number;
};

export default function ImportSources({ feeds, pendingFetches }: ImportProps) {
    const { state, prepare, allow, startImport, cancel } = useSourceImport();
    const input = useRef<HTMLInputElement>(null);
    useDocumentTitle('Import sources');
    const busy = state.kind === 'preparing' || state.kind === 'importing' || state.kind === 'leaving';
    const preparingProvider = state.kind === 'preparing' ? state.provider : null;
    const failure = (provider: string) =>
        state.kind === 'failed' && state.provider === provider ? state.message : null;

    return (
        <DataSettings>
            <Frame gap="5xl">
                <Frame gap="m">
                    <Text as="h1" size="2xl" weight="medium">
                        Import sources
                    </Text>
                    <Frame maxWidth="xl">
                        <Text tone="muted">Folders become tags, and sources you already follow stay as they are.</Text>
                    </Frame>
                </Frame>

                <Frame gap="4xl">
                    <Frame as="section" aria-labelledby="opml-title" gap="l">
                        <Frame gap="2xs" maxWidth="lg">
                            <Text as="h2" id="opml-title" size="lg" weight="medium">
                                From an OPML file
                            </Text>
                            <Text size="sm" tone="muted">
                                Upload an export from Reeder, NetNewsWire or another RSS reader. A feed in several
                                folders gets each folder’s tag.
                            </Text>
                        </Frame>
                        <input
                            ref={input}
                            type="file"
                            accept=".opml,.xml,text/xml,application/xml,text/x-opml"
                            hidden
                            aria-label="OPML file"
                            onChange={(event) => {
                                const file = event.target.files?.[0];
                                event.target.value = '';
                                if (file) void prepare('opml', file);
                            }}
                        />
                        <Frame align="start" gap="s">
                            <Button variant="secondary" disabled={busy} onClick={() => input.current?.click()}>
                                <UploadIcon />
                                {preparingProvider === 'opml' ? 'Loading' : 'Choose OPML file'}
                            </Button>
                            <ImportError message={failure('opml')} />
                        </Frame>
                    </Frame>

                    <YouTubeImport
                        busy={busy}
                        error={failure('youtube')}
                        loading={preparingProvider === 'youtube'}
                        onFile={(file) => void prepare('youtube', file)}
                    />

                    <Frame as="section" aria-labelledby="apps-title" gap="xl">
                        <Frame gap="2xs" maxWidth="lg">
                            <Text as="h2" id="apps-title" size="lg" weight="medium">
                                From another app
                            </Text>
                            <Text size="sm" tone="muted">
                                Morgenblau reads your list from the other app. Your sources there stay as they are.
                            </Text>
                        </Frame>
                        <Frame gap="xl">
                            {(
                                [
                                    {
                                        provider: 'skyreader',
                                        name: 'Skyreader',
                                        description: 'RSS feeds, categories and tags',
                                    },
                                    {
                                        provider: 'glean',
                                        name: 'Glean',
                                        description: 'RSS feeds and categories',
                                    },
                                ] as const
                            ).map(({ provider, name, description }) => (
                                <Frame key={provider} gap="m">
                                    <Frame
                                        direction={{ base: 'column', sm: 'row' }}
                                        align={{ base: 'start', sm: 'center' }}
                                        justify={{ sm: 'between' }}
                                        gap="m"
                                    >
                                        <Frame gap="2xs">
                                            <Text as="h3" size="sm" weight="medium">
                                                {name}
                                            </Text>
                                            <Text size="sm" tone="subtle">
                                                {description}
                                            </Text>
                                        </Frame>
                                        <Frame align={{ base: 'start', sm: 'end' }} gap="s">
                                            <Button
                                                variant="secondary"
                                                disabled={busy || state.kind === 'asking'}
                                                onClick={() => void prepare(provider)}
                                            >
                                                {preparingProvider === provider ? 'Loading' : `Import from ${name}`}
                                            </Button>
                                            <ImportError message={failure(provider)} end />
                                        </Frame>
                                    </Frame>
                                    {(state.kind === 'asking' || state.kind === 'leaving') &&
                                    state.provider === provider ? (
                                        <PrivateListAsk
                                            provider={provider}
                                            leaving={state.kind === 'leaving'}
                                            onAllow={() => void allow(provider)}
                                            onCancel={cancel}
                                        />
                                    ) : null}
                                    {state.kind === 'unread' && state.provider === provider ? (
                                        <PrivateListUnread
                                            provider={provider}
                                            privateList={state.privateList}
                                            onRetry={() => void allow(provider)}
                                        />
                                    ) : null}
                                </Frame>
                            ))}
                        </Frame>
                    </Frame>
                </Frame>
                <Frame maxWidth="lg">
                    <ImportHint />
                </Frame>
            </Frame>

            <ImportDialog
                feeds={feeds}
                pendingFetches={pendingFetches}
                state={state}
                onCancel={cancel}
                onConfirm={(plan) => void startImport(plan)}
                onRetry={(outcome) => void startImport({ sources: outcome.remaining, warnings: [] }, outcome)}
            />
        </DataSettings>
    );
}

function ImportError({ message, end = false }: { message: string | null; end?: boolean }) {
    if (!message) return null;
    return (
        <Frame alignSelf="stretch" maxWidth="lg">
            <Text role="alert" size="sm" tone="destructive" align={end ? { sm: 'end' } : undefined}>
                {message}
            </Text>
        </Frame>
    );
}

function YouTubeImport({
    busy,
    error,
    loading,
    onFile,
}: {
    busy: boolean;
    error: string | null;
    loading: boolean;
    onFile: (file: File) => void;
}) {
    const input = useRef<HTMLInputElement>(null);
    return (
        <Frame as="section" aria-labelledby="youtube-title" gap="l">
            <Text as="h2" id="youtube-title" size="lg" weight="medium">
                From YouTube
            </Text>
            <input
                ref={input}
                type="file"
                accept=".csv,text/csv"
                hidden
                aria-label="YouTube subscriptions CSV"
                onChange={(event) => {
                    const file = event.target.files?.[0];
                    event.target.value = '';
                    if (file) onFile(file);
                }}
            />
            <Frame align="start" gap="s">
                <Button
                    variant="secondary"
                    disabled={busy}
                    aria-describedby="youtube-help"
                    onClick={() => input.current?.click()}
                >
                    <UploadIcon />
                    {loading ? 'Loading' : 'Import YouTube subscriptions'}
                </Button>
                <ImportError message={error} />
                <Frame alignSelf="stretch" maxWidth="lg">
                    <Text id="youtube-help" size="sm" tone="muted">
                        Export your YouTube subscriptions from{' '}
                        <Link
                            href="https://takeout.google.com/takeout/custom/youtube"
                            target="_blank"
                            rel="noopener noreferrer"
                            variant="underline"
                        >
                            Google Takeout
                        </Link>
                        , then extract and upload the subscriptions CSV file.
                    </Text>
                </Frame>
            </Frame>
        </Frame>
    );
}

function PrivateListAsk({
    provider,
    leaving,
    onAllow,
    onCancel,
}: {
    provider: ListProvider;
    leaving: boolean;
    onAllow: () => void;
    onCancel: () => void;
}) {
    const name = LIST_NAMES[provider];
    return (
        <Frame background="muted" gap="l" padding="l" radius="lg">
            <Frame align="start" direction="row" gap="m">
                <Frame paddingTop="3xs">
                    <ShieldIcon size="md" tone="muted" />
                </Frame>
                <Frame gap="2xs">
                    <Text size="sm" weight="medium">
                        {name} keeps your list private
                    </Text>
                    <Text size="sm" tone="muted" wrap="pretty">
                        Your account asks you to let Morgenblau read it. Morgenblau only reads the list and changes
                        nothing in {name}. You come back here when you’re done.
                    </Text>
                </Frame>
            </Frame>
            <Frame direction="row" gap="s" paddingStart="3xl" wrap>
                <Button onClick={onAllow} disabled={leaving} size="sm" variant="secondary">
                    Continue to your account
                </Button>
                <Button onClick={onCancel} disabled={leaving} size="sm" variant="ghost">
                    Cancel
                </Button>
            </Frame>
        </Frame>
    );
}

const UNREAD: Record<Exclude<PrivateList, 'ask' | 'read'>, (name: string) => string> = {
    declined: (name) => `Morgenblau didn’t get permission to read your ${name} list, so nothing was imported.`,
    unreadable: (name) => `Morgenblau couldn’t read your private ${name} list, so nothing was imported.`,
    unsupported: (name) =>
        `The service that hosts your account can’t keep private lists yet, and ${name} shares none of your sources publicly. Export an OPML file from ${name} and import it above.`,
};

function PrivateListUnread({
    provider,
    privateList,
    onRetry,
}: {
    provider: ListProvider;
    privateList: Exclude<PrivateList, 'ask' | 'read'>;
    onRetry: () => void;
}) {
    return (
        <Frame align="start" direction="row" gap="m" role="alert">
            <Frame paddingTop="3xs">
                <AlertIcon size="md" tone="error-icon" />
            </Frame>
            <Frame gap="s">
                <Text size="sm" tone="muted" wrap="pretty">
                    {UNREAD[privateList](LIST_NAMES[provider])}
                </Text>
                {privateList === 'unsupported' ? null : (
                    <Frame direction="row">
                        <Button onClick={onRetry} size="sm" variant="secondary">
                            Try again
                        </Button>
                    </Frame>
                )}
            </Frame>
        </Frame>
    );
}

const PUBLIC_ONLY: Partial<Record<PrivateList, (name: string) => string>> = {
    declined: (name) =>
        `Morgenblau didn’t get permission to read your private ${name} list, so only the sources ${name} shares publicly are here.`,
    unreadable: (name) =>
        `Morgenblau couldn’t read your private ${name} list, so only the sources ${name} shares publicly are here.`,
    unsupported: (name) =>
        `The service that hosts your account can’t keep private lists yet, so only the sources ${name} shares publicly are here.`,
};

function PrivateListNote({ plan }: { plan: ImportPlan }) {
    if (!plan.provider || !plan.privateList) return null;
    const name = LIST_NAMES[plan.provider];
    if (plan.privateList === 'read') {
        return (
            <Frame align="center" direction="row" gap="s">
                <CheckIcon size="md" tone="success-icon" />
                <Text size="sm" tone="muted">
                    Morgenblau can read your {name} list
                </Text>
            </Frame>
        );
    }
    const note = PUBLIC_ONLY[plan.privateList];
    if (!note) return null;
    return (
        <Text size="sm" tone="muted" wrap="pretty">
            {note(name)}
        </Text>
    );
}

function ImportDialog({
    feeds,
    pendingFetches,
    state,
    onCancel,
    onConfirm,
    onRetry,
}: ImportProps & {
    state: ImportState;
    onCancel: () => void;
    onConfirm: (plan: ImportPlan) => void;
    onRetry: (outcome: ImportOutcome) => void;
}) {
    if (state.kind !== 'confirm' && state.kind !== 'importing' && state.kind !== 'done') return null;
    return (
        <Dialog.Root
            open
            onOpenChange={(open, details) => {
                if (state.kind === 'importing') details.cancel();
                else if (!open) onCancel();
            }}
        >
            <Dialog.Portal>
                <DialogBackdrop />
                <DialogPopup size="md" short>
                    <ImportDialogContent
                        feeds={feeds}
                        pendingFetches={pendingFetches}
                        state={state}
                        onConfirm={onConfirm}
                        onRetry={onRetry}
                    />
                </DialogPopup>
            </Dialog.Portal>
        </Dialog.Root>
    );
}

function ImportDialogContent({
    feeds,
    pendingFetches,
    state,
    onConfirm,
    onRetry,
}: ImportProps & {
    state: Extract<ImportState, { kind: 'confirm' | 'importing' | 'done' }>;
    onConfirm: (plan: ImportPlan) => void;
    onRetry: (outcome: ImportOutcome) => void;
}) {
    if (state.kind === 'confirm') {
        return <ImportConfirmation plan={state.plan} onConfirm={() => onConfirm(state.plan)} />;
    }
    if (state.kind === 'done') {
        return (
            <ImportReceipt
                feeds={feeds}
                outcome={state.outcome}
                pendingFetches={pendingFetches}
                onRetry={() => onRetry(state.outcome)}
            />
        );
    }
    return (
        <Frame gap="2xl">
            <Frame gap="m">
                <Dialog.Title render={<Text as="h2" size="lg" weight="medium" />}>Importing sources</Dialog.Title>
                <Dialog.Description render={<Text size="sm" tone="muted" />} role="status">
                    {state.completed} of {state.total} processed. Keep this page open.
                </Dialog.Description>
            </Frame>
            <ProgressBar value={state.completed} max={state.total} aria-label="Sources processed" />
        </Frame>
    );
}

function ImportReceipt({
    feeds,
    pendingFetches,
    outcome,
    onRetry,
}: ImportProps & { outcome: ImportOutcome; onRetry: () => void }) {
    const paused = outcome.remaining.length > 0;
    return (
        <Frame gap="2xl">
            <Frame gap="m">
                <Dialog.Title render={<Text as="h2" size="lg" weight="medium" />}>
                    {paused ? 'Import paused' : 'Subscriptions saved'}
                </Dialog.Title>
                {outcome.imported.length > 0 && (
                    <Frame paddingBottom="2xs">
                        <Dialog.Description render={<Text size="sm" tone="muted" />}>
                            {paused
                                ? 'Morgenblau saved the subscriptions it imported.'
                                : 'Your subscriptions are saved.'}{' '}
                            Morgenblau fetches their posts in the background, so you can close this dialog.
                        </Dialog.Description>
                    </Frame>
                )}
                <ImportResult feeds={feeds} outcome={outcome} pendingFetches={pendingFetches} onRetry={onRetry} />
            </Frame>
            <Frame direction="row" justify="end" gap="s">
                <Dialog.Close
                    nativeButton={false}
                    render={
                        <Button
                            variant="ghost"
                            nativeButton={false}
                            render={<Link href={PATHS.sources} variant="plain" />}
                        />
                    }
                >
                    View sources
                </Dialog.Close>
                <Dialog.Close render={<Button variant="secondary" />}>Done</Dialog.Close>
            </Frame>
        </Frame>
    );
}

function ImportConfirmation({ plan, onConfirm }: { plan: ImportPlan; onConfirm: () => void }) {
    const count = plan.sources.length;
    return (
        <Frame gap="2xl">
            <Frame gap="l">
                <Frame gap="m">
                    <PrivateListNote plan={plan} />
                    <Dialog.Title render={<Text as="h2" size="lg" weight="medium" />}>
                        Import {count} {count === 1 ? 'source' : 'sources'}?
                    </Dialog.Title>
                    <Dialog.Description render={<Text size="sm" tone="muted" />}>
                        Morgenblau adds the new sources. Sources you already follow keep their names and primary status,
                        and the imported tags merge with yours.
                    </Dialog.Description>
                </Frame>
                {plan.warnings.length > 0 && (
                    <Accordion tone="muted">
                        <AccordionItem value="warnings">
                            <AccordionTrigger>Import warnings ({plan.warnings.length})</AccordionTrigger>
                            <AccordionContent>
                                <BulletList>
                                    {plan.warnings.map((warning, index) => (
                                        <BulletItem key={index}>{warning}</BulletItem>
                                    ))}
                                </BulletList>
                            </AccordionContent>
                        </AccordionItem>
                    </Accordion>
                )}
                <SourcesHint />
            </Frame>
            <Frame direction="row" justify="end" gap="s">
                <Dialog.Close render={<Button variant="ghost" />}>Cancel</Dialog.Close>
                <Button onClick={onConfirm}>Import sources</Button>
            </Frame>
        </Frame>
    );
}

function ImportResult({
    feeds,
    pendingFetches,
    outcome,
    onRetry,
}: ImportProps & { outcome: ImportOutcome; onRetry: () => void }) {
    return (
        <Frame gap="m">
            <Text size="sm" tone="muted">
                {outcome.added} added, {outcome.updated} updated, {outcome.unchanged} already up to date.
            </Text>
            {outcome.error && (
                <Text size="sm" tone="destructive">
                    {outcome.error}
                </Text>
            )}
            <ImportFailures failures={outcome.failures} />
            {outcome.imported.length > 0 && (
                <ImportCollection feeds={feeds} pendingFetches={pendingFetches} sources={outcome.imported} />
            )}
            {outcome.remaining.length > 0 && (
                <>
                    <Text size="sm" tone="muted">
                        Sources still to check: {outcome.remaining.length}. Retrying keeps what’s already imported and
                        doesn’t add it twice.
                    </Text>
                    <Frame direction="row">
                        <Button variant="secondary" onClick={onRetry}>
                            Retry remaining sources
                        </Button>
                    </Frame>
                </>
            )}
        </Frame>
    );
}

const IMPORT_POLL_MS = 2_000;
const COLLECTION_PROPS = ['feeds', 'pendingFetches'];

function ImportCollection({ feeds, pendingFetches, sources }: ImportProps & { sources: ImportSource[] }) {
    const { start, stop } = usePoll(IMPORT_POLL_MS, { only: COLLECTION_PROPS }, { autoStart: false });
    const fetching = pendingFetches > 0;
    useEffect(() => {
        router.reload({ only: COLLECTION_PROPS });
    }, []);
    useEffect(() => {
        if (!fetching) return;
        start();
        return stop;
    }, [fetching, start, stop]);
    if (!feeds) {
        return (
            <Text role="status" size="sm" tone="muted">
                Checking posts…
            </Text>
        );
    }
    const byURL = new Map(feeds.map((source) => [source.feedUrl, source]));
    const unavailable = sources.filter((source) => byURL.get(source.feedUrl)?.fetchStatus === 'unavailable');
    if (unavailable.length === 0) return null;
    return (
        <Accordion tone="muted">
            <AccordionItem value="collection">
                <AccordionTrigger>
                    Morgenblau can’t fetch posts from {unavailable.length}{' '}
                    {unavailable.length === 1 ? 'source' : 'sources'}
                </AccordionTrigger>
                <AccordionContent>
                    <BulletList>
                        {unavailable.map((source) => (
                            <BulletItem key={source.feedUrl}>{source.title || source.feedUrl}</BulletItem>
                        ))}
                    </BulletList>
                </AccordionContent>
            </AccordionItem>
        </Accordion>
    );
}

function ImportFailures({ failures }: { failures: ImportOutcome['failures'] }) {
    if (failures.length === 0) return null;
    return (
        <Frame as="ul" gap="s">
            {failures.map((failure) => (
                <Frame as="li" key={failure.feedUrl}>
                    <Text size="sm" tone="destructive" break="words">
                        {failure.feedUrl}: {failure.message}
                    </Text>
                </Frame>
            ))}
        </Frame>
    );
}
