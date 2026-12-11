import { Dialog } from '@base-ui/react/dialog';
import { router, usePoll } from '@inertiajs/react';
import { useEffect, useState } from 'react';
import { toast } from 'sonner';

import { AlertIcon, BookmarkPlusIcon, CheckIcon, ClockIcon, EyeIcon, InfoIcon, LockIcon } from '@/components/icons';
import { Button } from '@/components/ui/button';
import { DialogBackdrop, DialogPopup } from '@/components/ui/dialog';
import { FactCard, FactCards } from '@/components/ui/fact-card';
import { Link } from '@/components/ui/link';
import { ProgressBar } from '@/components/ui/progress-bar';
import { Frame } from '@/design/frame';
import { Text } from '@/design/text';
import { useSearch } from '@/hooks/use-app-location';
import { PATHS } from '@/lib/paths';
import { counted, formatCount, OPEN_SWITCH_PARAM, switchPhase, type PrivateStorage } from '@/lib/private-storage';

const TITLE = 'Sources and saved articles';
const POLL_MS = 2_000;
const PROPS = ['privateStorage'];

function startMove() {
    router.post(
        PATHS.privateStorage,
        {},
        {
            preserveScroll: true,
            only: PROPS,
            onSuccess: () =>
                toast.success('Morgenblau is making them private', {
                    description: 'You can keep reading. Anything you add from now on is private already.',
                }),
        },
    );
}

export function PrivateStorageSection({ data }: { data: PrivateStorage }) {
    const phase = switchPhase(data);
    const { start, stop } = usePoll(POLL_MS, { only: PROPS }, { autoStart: false });
    useEffect(() => {
        if (phase !== 'moving') return;
        start();
        return stop;
    }, [phase, start, stop]);
    if (phase === null) return null;
    const move = data.move ?? { moved: 0, total: 0 };
    const views = {
        public: () => <PublicForNow />,
        offer: () => <Offer data={data} />,
        moving: () => <Moving moved={move.moved} total={move.total} />,
        failed: () => <Failed moved={move.moved} total={move.total} />,
        done: () => <Done />,
    };
    return (
        <Frame as="section" aria-label={TITLE} gap="xl">
            <Text as="h2" size="lg" weight="medium">
                {TITLE}
            </Text>
            {views[phase]()}
        </Frame>
    );
}

function Offer({ data }: { data: PrivateStorage }) {
    const search = useSearch();
    const [open, setOpen] = useState(() => new URLSearchParams(search).has(OPEN_SWITCH_PARAM));
    return (
        <Frame align="start" gap="l">
            <Text size="sm" tone="muted" wrap="pretty">
                Anyone can look up the sources you follow and the articles you save on your account. You can store them
                privately instead, so nobody else can look them up.
            </Text>
            <Button onClick={() => setOpen(true)} variant="secondary">
                Make them private
            </Button>
            <Dialog.Root open={open} onOpenChange={setOpen}>
                <Dialog.Portal>
                    <DialogBackdrop />
                    <DialogPopup size="md">
                        <Frame gap="2xl">
                            <Dialog.Title render={<Text as="h2" size="lg" weight="medium" wrap="balance" />}>
                                Store your sources and saved articles privately?
                            </Dialog.Title>
                            <FactCards>
                                <FactCard
                                    icon={<LockIcon size="md" />}
                                    title="Your sources and saved articles become private"
                                    tone="blue"
                                >
                                    Morgenblau moves {whatMoves(data)} to private storage in your account, where nobody
                                    else can look them up.
                                </FactCard>
                                <FactCard icon={<BookmarkPlusIcon size="md" />} title="Private from now on">
                                    Anything you add or save is private right away, even while Morgenblau is moving the
                                    rest.
                                </FactCard>
                                <FactCard
                                    icon={<ClockIcon size="md" />}
                                    iconLift="low"
                                    title="Switching takes a minute"
                                >
                                    You can keep reading in the meantime.
                                </FactCard>
                                {data.standardfeed > 0 ? (
                                    <FactCard icon={<EyeIcon size="md" />} title="Standardfeed follows stay public">
                                        Standardfeed has no private follows, so anyone can still see the{' '}
                                        {data.standardfeed === 1
                                            ? 'publication'
                                            : `${formatCount(data.standardfeed)} publications`}{' '}
                                        you follow there.
                                    </FactCard>
                                ) : null}
                            </FactCards>
                            <Frame direction="row" gap="s" justify="end">
                                <Dialog.Close render={<Button variant="ghost" />}>Cancel</Dialog.Close>
                                <Button
                                    onClick={() => {
                                        setOpen(false);
                                        startMove();
                                    }}
                                >
                                    Make them private
                                </Button>
                            </Frame>
                        </Frame>
                    </DialogPopup>
                </Dialog.Portal>
            </Dialog.Root>
        </Frame>
    );
}

function whatMoves({ sources, saves }: PrivateStorage) {
    const parts = [
        sources > 0 ? counted(sources, 'source', 'sources') : '',
        saves > 0 ? counted(saves, 'saved article', 'saved articles') : '',
    ].filter(Boolean);
    return parts.length === 0 ? 'your sources and saved articles' : `your ${parts.join(' and ')}`;
}

function Moving({ moved, total }: { moved: number; total: number }) {
    return (
        <Frame gap="m" role="status">
            <Frame align="baseline" direction="row" gap="m" justify="between">
                <Text size="sm" weight="medium">
                    Making them private
                </Text>
                {total > 0 ? (
                    <Text numeric="tabular" size="sm" tone="muted">
                        {formatCount(moved)} of {formatCount(total)}
                    </Text>
                ) : null}
            </Frame>
            <ProgressBar
                aria-label="Sources and saved articles made private"
                max={Math.max(total, 1)}
                tone="atmosphere"
                value={moved}
            />
            <Text size="sm" tone="muted" wrap="pretty">
                You can leave this page and keep reading. Anything you add meanwhile is private already.
            </Text>
        </Frame>
    );
}

function Failed({ moved, total }: { moved: number; total: number }) {
    return (
        <Frame gap="l" role="alert">
            <Frame align="start" direction="row" gap="m">
                <Frame paddingTop="3xs">
                    <AlertIcon size="md" tone="error-icon" />
                </Frame>
                <Frame gap="2xs">
                    <Text size="sm" weight="medium">
                        Stopped at {formatCount(moved)} of {formatCount(total)}
                    </Text>
                    <Text size="sm" tone="muted" wrap="pretty">
                        Morgenblau couldn’t reach your account. Anything you added is private already, and the{' '}
                        {formatCount(total - moved)} left stay public until they move.
                    </Text>
                </Frame>
            </Frame>
            <Frame direction="row" paddingStart="3xl">
                <Button onClick={startMove} variant="secondary">
                    Try again
                </Button>
            </Frame>
        </Frame>
    );
}

function PublicForNow() {
    return (
        <Frame align="start" direction="row" gap="m">
            <Frame paddingTop="3xs">
                <InfoIcon size="md" tone="muted" />
            </Frame>
            <Frame gap="2xs">
                <Text size="sm" weight="medium">
                    Public for now
                </Text>
                <Text size="sm" tone="muted" wrap="pretty">
                    Anyone can look up the sources you follow and the articles you save on your account. The service
                    that hosts your account can’t keep them private yet. When it can, you can make them private here.
                </Text>
            </Frame>
        </Frame>
    );
}

function Done() {
    return (
        <Frame align="start" direction="row" gap="m" role="status">
            <Frame paddingTop="3xs">
                <CheckIcon size="md" tone="success-icon" />
            </Frame>
            <Frame gap="2xs">
                <Text size="sm" weight="medium">
                    Your sources and saved articles are stored privately in your account
                </Text>
                <Text size="sm" tone="muted" wrap="pretty">
                    You can look at them on{' '}
                    <Link href="https://pds.ls/spaces" rel="noopener noreferrer" target="_blank" variant="underline">
                        pds.ls
                        <Text as="span" visuallyHidden>
                            {' '}
                            (opens in a new tab)
                        </Text>
                    </Link>
                    , where you sign in with your account.
                </Text>
            </Frame>
        </Frame>
    );
}
