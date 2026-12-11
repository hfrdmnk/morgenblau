import { Form, router, usePage } from '@inertiajs/react';
import { useEffect, useState, type ReactNode } from 'react';

import { AlertIcon } from '@/components/icons';
import { PersonAvatar } from '@/components/person-avatar';
import { Button } from '@/components/ui/button';
import { Autocomplete, ComboboxContent, ComboboxInput, ComboboxItem, ComboboxList } from '@/components/ui/combobox';
import { Input } from '@/components/ui/input';
import { Link } from '@/components/ui/link';
import { Frame } from '@/design/frame';
import { Text } from '@/design/text';
import { useDocumentTitle } from '@/hooks/use-document-title';
import { api, clearOfflineCopies } from '@/lib/api';
import { PATHS } from '@/lib/paths';

const LOGIN_ERRORS: Record<string, ReactNode> = {
    callback: 'Sign-in didn’t finish. Try again.',
    alpha: (
        <>
            Morgenblau is in an invite-only alpha while I finish the essentials. Sign up to my newsletter on{' '}
            <Link href="https://morgen.blue">morgen.blue</Link> to follow the progress and hear when it opens up.
        </>
    ),
};

const TYPEAHEAD_SEARCH = 'https://typeahead.waow.tech/xrpc/tech.waow.typeahead.searchActors';

type LoginProps = {
    error?: string | null;
    handle?: string;
    devLoginEnabled?: boolean;
};

export default function Login({ error = null, handle = '', devLoginEnabled = false }: LoginProps) {
    const { errors } = usePage().props;
    useDocumentTitle('Sign in');

    useEffect(() => {
        void clearOfflineCopies();
    }, []);

    return (
        <Frame as="main" minHeight="screen" align="center" justify="center" paddingX="2xl" paddingY="5xl">
            <Frame width="full" maxWidth="sm" gap="4xl">
                <Frame as="header" gap="xl">
                    <img src="/favicon.svg" alt="" width={40} height={40} />
                    <Frame gap="s">
                        <Text size="sm" weight="medium" tone="muted">
                            Morgenblau
                        </Text>
                        <Text as="h1" size="3xl" weight="medium" tracking="tight">
                            Sign in with your Atmosphere account
                        </Text>
                        <Text size="sm" tone="muted">
                            Your account is your identity across AT Protocol apps.
                        </Text>
                    </Frame>
                </Frame>

                <Form action={PATHS.oauthLogin} method="post">
                    {({ processing }) => (
                        <Frame gap="l">
                            <HandleField error={errors.handle ?? LOGIN_ERRORS[error ?? '']} handle={handle} />
                            <Button type="submit" disabled={processing}>
                                {processing ? 'Signing in…' : 'Continue'}
                            </Button>
                        </Frame>
                    )}
                </Form>
                {devLoginEnabled ? <DevelopmentLogin /> : null}
            </Frame>
        </Frame>
    );
}

function HandleField({ error, handle }: { error?: ReactNode; handle: string }) {
    const [value, setValue] = useState(handle);
    const [search, setSearch] = useState('');
    const [open, setOpen] = useState(false);
    const actors = useActorSuggestions(search);
    const shown = open && actors.length > 0;
    return (
        <Frame gap="s">
            <Text as="label" htmlFor="handle" size="sm" weight="medium">
                Handle
            </Text>
            <Autocomplete
                filter={null}
                items={actors}
                itemToStringValue={(actor: Actor) => actor.handle}
                onOpenChange={setOpen}
                onValueChange={(next, details) => {
                    setValue(next);
                    if (details.reason === 'input-change') setSearch(next);
                }}
                open={shown}
                value={value}
            >
                <ComboboxInput
                    id="handle"
                    name="handle"
                    type="text"
                    autoComplete="username"
                    autoCapitalize="none"
                    autoCorrect="off"
                    enterKeyHint="go"
                    autoFocus={!window.matchMedia('(pointer: coarse)').matches}
                    aria-describedby={error ? 'handle-error' : undefined}
                    aria-invalid={Boolean(error)}
                    onBlur={() => setOpen(false)}
                    onKeyDown={(event) => {
                        if (event.key !== 'Escape' || shown) return;
                        event.preventBaseUIHandler();
                        setOpen(false);
                    }}
                    inputMode="text"
                    placeholder="you.example"
                    render={<Input />}
                    required
                    spellCheck={false}
                />
                <ComboboxContent>
                    <ComboboxList>
                        {(actor: Actor) => (
                            <ComboboxItem key={actor.did} value={actor} padded>
                                <PersonAvatar size="sm" seed={actor.did} src={actor.avatar} />
                                <Frame as="span" minWidth={0}>
                                    <Text as="span" truncate weight="medium">
                                        {actor.displayName || actor.handle}
                                    </Text>
                                    <Text as="span" truncate tone="subtle">
                                        @{actor.handle}
                                    </Text>
                                </Frame>
                            </ComboboxItem>
                        )}
                    </ComboboxList>
                </ComboboxContent>
            </Autocomplete>
            {error ? (
                <Frame id="handle-error" role="alert" direction="row" align="start" gap="s">
                    <Frame paddingTop="3xs">
                        <AlertIcon size="md" tone="destructive" />
                    </Frame>
                    <Text size="sm" tone="destructive">
                        {error}
                    </Text>
                </Frame>
            ) : null}
        </Frame>
    );
}

type Actor = { did: string; handle: string; displayName?: string; avatar?: string };

const SUGGESTION_DELAY_MS = 350;

function useActorSuggestions(input: string) {
    const [actors, setActors] = useState<Actor[]>([]);
    const query = input.trim().replace(/^@/, '');
    useEffect(() => {
        if (!query) return;
        const controller = new AbortController();
        const timer = window.setTimeout(() => {
            const params = new URLSearchParams({ q: query, limit: '5' });
            void api<{ actors?: Actor[] }>(`${TYPEAHEAD_SEARCH}?${params}`, { signal: controller.signal })
                .then((result) => setActors(result.actors ?? []))
                .catch(() => {
                    if (!controller.signal.aborted) setActors([]);
                });
        }, SUGGESTION_DELAY_MS);
        return () => {
            window.clearTimeout(timer);
            controller.abort();
        };
    }, [query]);
    return query ? actors : [];
}

function DevelopmentLogin() {
    const [pending, setPending] = useState(false);
    const [error, setError] = useState(false);

    function login() {
        const fail = () => {
            setError(true);
            return false;
        };
        router.post(PATHS.devLogin, undefined, {
            onStart: () => {
                setPending(true);
                setError(false);
            },
            onFinish: () => setPending(false),
            onHttpException: fail,
            onNetworkError: fail,
        });
    }

    return (
        <Frame as="aside" gap="m" radius="xl" background="muted" padding="l" aria-label="Development login">
            <Text size="sm" weight="medium">
                Development account
            </Text>
            <Text size="sm" tone="muted">
                Uses the server’s configured account. Changes write to its real PDS.
            </Text>
            <Button disabled={pending} onClick={login}>
                {pending ? 'Signing in…' : 'Log me in'}
            </Button>
            {error && (
                <Text role="alert" size="sm" tone="destructive">
                    Could not sign in. Check the server credentials and try again.
                </Text>
            )}
        </Frame>
    );
}
