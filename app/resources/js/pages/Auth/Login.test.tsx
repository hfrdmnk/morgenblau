import { GlobalRegistrator } from '@happy-dom/global-registrator';
import { afterAll, afterEach, expect, test } from 'bun:test';

GlobalRegistrator.register({ url: 'http://app.example.com/login' });
const { act } = await import('react');
const { default: Login } = await import('./Login');
const { api } = await import('@/lib/api');
const { renderPage, settle, visits } = await import('../../test/inertia');
Object.assign(globalThis, { IS_REACT_ACT_ENVIRONMENT: true });

const realFetch = globalThis.fetch;
let cleanup = () => {};
afterEach(() => {
    cleanup();
    cleanup = () => {};
    globalThis.fetch = realFetch;
});
afterAll(() => GlobalRegistrator.unregister());

test('opening the sign-in page clears the previous reader’s offline copies', async () => {
    globalThis.fetch = (async () => Response.json({ entries: ['an earlier reader’s day'] })) as unknown as typeof fetch;
    await api('/api/digest', { offline: true });

    cleanup = (await renderPage(() => <Login />)).unmount;

    globalThis.fetch = (async () => {
        throw new TypeError('Failed to fetch');
    }) as unknown as typeof fetch;
    expect(await api('/api/digest', { offline: true }).catch((e: unknown) => e)).toBeInstanceOf(TypeError);
});

test('the handle’s validation error shows inline under the field', async () => {
    const page = await renderPage(() => <Login />, {
        props: { errors: { handle: 'Couldn’t start sign-in with that handle. Check the spelling and try again.' } },
    });
    cleanup = page.unmount;

    expect(page.container.querySelector('[role="alert"]')!.textContent).toContain('Couldn’t start sign-in');
});

test('a failed callback’s error code and the handle come back as an inline error and a prefilled field', async () => {
    const page = await renderPage(() => <Login error="callback" handle="reader.example" />);
    cleanup = page.unmount;

    expect(page.container.querySelector<HTMLInputElement>('#handle')!.value).toBe('reader.example');
    expect(page.container.querySelector('[role="alert"]')!.textContent).toContain('Sign-in didn’t finish');
});

test('an account outside the alpha is pointed to the newsletter on morgen.blue', async () => {
    const page = await renderPage(() => <Login error="alpha" />);
    cleanup = page.unmount;

    const alert = page.container.querySelector('[role="alert"]')!;
    expect(alert.textContent).toContain('invite-only alpha');
    expect(alert.querySelector('a')!.getAttribute('href')).toBe('https://morgen.blue');
});

test('the handle form posts to the OAuth login route through Inertia', async () => {
    const page = await renderPage(() => <Login handle="reader.example" />);
    cleanup = page.unmount;

    await act(async () => page.container.querySelector<HTMLButtonElement>('button[type="submit"]')!.click());
    await settle();

    expect(visits.map(({ method, url }) => `${method} ${url}`)).toEqual(['post /oauth/login']);
    expect(visits[0].data).toEqual({ handle: 'reader.example' });
});

test('development login shows only when the server enables it, and posts to the dev login route', async () => {
    const hidden = await renderPage(() => <Login />);
    expect(hidden.container.querySelector('[aria-label="Development login"]')).toBeNull();
    hidden.unmount();

    const shown = await renderPage(() => <Login devLoginEnabled />);
    cleanup = shown.unmount;
    const button = [...shown.container.querySelectorAll('button')].find((item) => item.textContent === 'Log me in');
    await act(async () => button!.click());
    await settle();

    expect(visits.map(({ method, url }) => `${method} ${url}`)).toEqual(['post /__dev/login']);
});
