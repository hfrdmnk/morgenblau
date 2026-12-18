import { GlobalRegistrator } from '@happy-dom/global-registrator';
import { afterAll, afterEach, expect, test } from 'bun:test';

import { animateWithoutWebAnimations } from '../../test/web-animations';

GlobalRegistrator.register({ url: 'http://app.example.com/library' });
animateWithoutWebAnimations();
const { act } = await import('react');
const { renderPage, settle, visits } = await import('../../test/inertia');
const { default: Library } = await import('./Index');
type LibrarySave = import('@/lib/library').LibrarySave;

Object.assign(globalThis, { IS_REACT_ACT_ENVIRONMENT: true });
const realFetch = globalThis.fetch;
const requested: string[] = [];
let unmount = () => {};

globalThis.fetch = Object.assign(
    async (url: Parameters<typeof fetch>[0]) => {
        requested.push(String(url));
        return Response.json([]);
    },
    { preconnect: realFetch.preconnect },
);

afterEach(() => {
    act(() => unmount());
    requested.length = 0;
});

afterAll(() => {
    globalThis.fetch = realFetch;
    GlobalRegistrator.unregister();
});

const saves: LibrarySave[] = [
    {
        rkey: '3save',
        itemUrl: 'https://blog.example.com/post',
        createdAt: '2026-11-01T00:00:00Z',
        title: 'An Example Post',
        entrySlug: 'example-post',
        minutes: 4,
        source: { title: 'Example Publication' },
    },
];

test('the Library lists the saves it was given and reads no API', async () => {
    const page = await renderPage(() => <Library saveCount={1} saves={{ data: saves, total: 1 }} tags={[]} />, {
        url: '/library',
    });
    unmount = page.unmount;

    expect(page.container.textContent).toContain('An Example Post');
    expect(page.container.textContent).toContain('Example Publication · 4 min');
    expect(requested).toEqual([]);
});

test('an empty Library says how saves get there', async () => {
    const page = await renderPage(() => <Library saveCount={0} saves={{ data: [], total: 0 }} tags={[]} />, {
        url: '/library',
    });
    unmount = page.unmount;

    expect(page.container.textContent).toContain('Nothing saved yet.');
});

test('removing a save hides it and deletes its record', async () => {
    const page = await renderPage(() => <Library saveCount={1} saves={{ data: saves, total: 1 }} tags={[]} />, {
        url: '/library',
    });
    unmount = page.unmount;

    await act(async () =>
        page.container.querySelector<HTMLButtonElement>('[aria-label="Remove from Library"]')!.click(),
    );
    await settle();

    const removal = visits.find((visit) => visit.method === 'delete');
    expect(removal?.url).toBe('/saves/3save');
    expect(page.container.textContent).not.toContain('An Example Post');
});

test('Everything shows its skeleton before the server answers', async () => {
    const page = await renderPage(() => <Library />, { url: '/library?view=everything&q=example' });
    unmount = page.unmount;
    await settle();

    expect(page.container.textContent).toContain('Loading your Library');
});
