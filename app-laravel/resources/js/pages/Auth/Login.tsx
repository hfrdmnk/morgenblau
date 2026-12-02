import { Form, router } from '@inertiajs/react';
import { useEffect, useState } from 'react';

import { AlertIcon } from '@/components/icons';
import { PersonAvatar } from '@/components/person-avatar';
import { Button } from '@/components/ui/button';
import { Autocomplete, ComboboxContent, ComboboxInput, ComboboxItem, ComboboxList } from '@/components/ui/combobox';
import { Input } from '@/components/ui/input';
import { Frame } from '@/design/frame';
import { Text } from '@/design/text';
import { useDocumentTitle } from '@/hooks/use-document-title';
import { api, clearOfflineCopies } from '@/lib/api';
import { PATHS } from '@/lib/paths';

const LOGIN_ERRORS: Record<string, string> = {
    handle: 'Couldn’t start sign-in with that handle. Check the spelling and try again.',
    callback: 'Sign-in didn’t finish. Try again.',
};

const TYPEAHEAD_SEARCH = 'https://typeahead.waow.tech/xrpc/tech.waow.typeahead.searchActors';

type LoginProps = {
    error?: string | null;
    handle?: string;
    devLoginEnabled?: boolean;
};

export default function Login({ error = null, handle = '', devLoginEnabled = false }: LoginProps) {
    const [pending, setPending] = useState(false);
    useDocumentTitle('Sign in');

    useEffect(() => {
        void clearOfflineCopies();
    }, []);

    useEffect(() => {
        const reset = () => setPending(false);
        window.addEventListener('pageshow', reset);
        return () => window.removeEventListener('pageshow', reset);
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

                <Form
                    action={PATHS.oauthLogin}
                    method="post"
                    onStart={() => setPending(true)}
                    onSuccess={() => setPending(false)}
                    onError={() => setPending(false)}
                    onHttpException={() => setPending(false)}
                    onNetworkError={() => setPending(false)}
                >
                    <Frame gap="l">
                        <HandleField code={error ?? ''} handle={handle} />
                        <Button type="submit" disabled={pending}>
                            {pending ? 'Signing in…' : 'Continue'}
                        </Button>
                    </Frame>
                </Form>
                {devLoginEnabled ? <DevelopmentLogin /> : null}
            </Frame>
        </Frame>
    );
}

function HandleField({ code, handle }: { code: string; handle: string }) {
    const error = LOGIN_ERRORS[code];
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
                    autoFocus={!window.matchMedia('(pointer: coarse)').matches}
                    aria-describedby={error && 'handle-error'}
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
            setPending(false);
            return false;
        };
        router.post(PATHS.devLogin, undefined, {
            onStart: () => {
                setPending(true);
                setError(false);
            },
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
