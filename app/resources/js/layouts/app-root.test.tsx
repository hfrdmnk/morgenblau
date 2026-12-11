import { GlobalRegistrator } from '@happy-dom/global-registrator';
import { afterAll, afterEach, expect, test } from 'bun:test';

GlobalRegistrator.register({ url: 'http://app.example.com/' });
const { act } = await import('react');
const { router } = await import('@inertiajs/react');
const { AppRoot } = await import('./app-root');
const { answerVisits, reader, renderPage, settle, visits } = await import('../test/inertia');

Object.assign(globalThis, { IS_REACT_ACT_ENVIRONMENT: true });
let unmount = () => {};

afterEach(async () => {
    await settle();
    act(() => unmount());
});

afterAll(() => GlobalRegistrator.unregister());

async function waitFor(find: () => Element | undefined) {
    for (let tries = 0; tries < 50 && !find(); tries++) await settle();
    return find();
}

function retryButton() {
    return [...document.querySelectorAll('button')].find((button) => button.textContent === 'Try again');
}

test('a page visit that cannot reach the server offers to try again, and the retry clears the notice', async () => {
    const page = await renderPage(
        () => (
            <AppRoot>
                <h1>Digest</h1>
            </AppRoot>
        ),
        { url: '/', user: reader },
    );
    unmount = page.unmount;

    answerVisits(() => {
        throw new TypeError('Failed to fetch');
    });
    await act(async () => router.visit('/library'));
    const retry = await waitFor(retryButton);
    expect(document.body.textContent).toContain('Morgenblau couldn’t be reached.');

    answerVisits((answered) => answered);
    const before = visits.length;
    await act(async () => (retry as HTMLButtonElement).click());
    expect(visits.slice(before).map(({ url }) => url)).toEqual(['/library']);
    expect(await waitFor(() => (retryButton() ? undefined : document.body))).toBeDefined();
});
