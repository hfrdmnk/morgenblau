import { GlobalRegistrator } from '@happy-dom/global-registrator';
import { afterAll, afterEach, expect, spyOn, test } from 'bun:test';
import { toast } from 'sonner';

import { animateWithoutWebAnimations } from '../../test/web-animations';

GlobalRegistrator.register({ url: 'http://app.example.com/user/did:plc:curator/recommendations' });
animateWithoutWebAnimations();
const { act } = await import('react');
const { reader, renderPage, settle, visits } = await import('../../test/inertia');
const { default: ShowRecommendations } = await import('./Show');

Object.assign(globalThis, { IS_REACT_ACT_ENVIRONMENT: true });
let unmount = () => {};

afterEach(() => {
    act(() => unmount());
    visits.length = 0;
});

afterAll(() => GlobalRegistrator.unregister());

const did = 'did:plc:curator';
const url = `/user/${did}/recommendations`;

const source = (title: string, frequency: string, lastPublishedAt: string, following = false) => ({
    key: `https://${title.toLowerCase()}.example.com/feed.xml`,
    kind: 'rss' as const,
    title,
    feedUrl: `https://${title.toLowerCase()}.example.com/feed.xml`,
    siteUrl: `https://${title.toLowerCase()}.example.com/`,
    frequency,
    totalEntries: 12,
    lastPublishedAt,
    following,
});

const recommendations = {
    did,
    handle: 'person.example',
    displayName: 'Example Person',
    sources: [
        source('Alpha', 'monthly', '2026-12-01T00:00:00Z'),
        source('Bravo', 'daily', '2026-11-01T00:00:00Z', true),
        source('Charlie', 'weekly', '2026-12-18T00:00:00Z'),
    ],
};

async function render(
    props: Partial<typeof recommendations> & { name?: string; description?: string } = {},
    signedIn = false,
    answer?: NonNullable<Parameters<typeof renderPage>[1]>['answer'],
) {
    const page = await renderPage(
        () => <ShowRecommendations did={did} recommendations={{ ...recommendations, ...props }} />,
        {
            url,
            user: signedIn ? reader : null,
            answer,
        },
    );
    unmount = page.unmount;
    return page;
}

function titles(container: HTMLElement): string[] {
    return [...container.querySelectorAll('[data-post-link]')].map((link) => link.textContent ?? '');
}

async function click(element: Element | null) {
    await act(async () => (element as HTMLElement).click());
    await settle();
}

test('a visitor signs in to follow and lands back on the list', async () => {
    const page = await render();
    const back = `/login?return=${encodeURIComponent(url)}`;

    expect(page.container.querySelector('h1')?.textContent).toBe('Example Person’s Recommendations');
    for (const follow of [
        page.container.querySelector('[aria-label="Follow Alpha"]'),
        [...page.container.querySelectorAll('button')].find((button) => button.textContent?.includes('Follow all')),
    ]) {
        await click(follow ?? null);
        expect(document.body.textContent).toContain('Sign in to follow');
        const signIn = [...document.querySelectorAll('a')].find((a) => a.textContent === 'Sign in');
        expect(signIn?.getAttribute('href')).toBe(back);
        await click([...document.querySelectorAll('button')].find((button) => button.textContent === 'Cancel') ?? null);
    }
    expect(visits.filter(({ method }) => method === 'post')).toEqual([]);
});

test('a list with its own title shows it and its description', async () => {
    const page = await render({ name: 'Slow Web Picks', description: 'Blogs that post rarely and well.' });

    expect(page.container.querySelector('h1')?.textContent).toBe('Slow Web Picks');
    expect(page.container.textContent).toContain('Blogs that post rarely and well.');
});

test('a signed-in reader follows a source from the list and sees what they already follow', async () => {
    const added = spyOn(toast, 'success').mockImplementation(() => 0);
    const page = await render({}, true, (page) => ({ ...page, flash: { followed: { followed: 1, failed: [] } } }));

    const bravo = [...page.container.querySelectorAll('li')].find((row) => row.textContent?.includes('Bravo'));
    expect(bravo?.textContent).toContain('Following');
    expect(bravo?.querySelector('[aria-label="Follow Bravo"]')).toBeNull();
    await click(page.container.querySelector('[aria-label="Follow Alpha"]'));

    expect(visits).toContainEqual({
        method: 'post',
        url: `${url}/follows`,
        data: { sources: ['https://alpha.example.com/feed.xml'] },
    });
    const [message] = added.mock.calls.at(-1) ?? [];
    added.mockRestore();
    expect(message).toBe('Source added');
});

test('visitors sort the list without changing what it holds', async () => {
    const page = await render();
    const choose = async (from: string, to: string) => {
        await click(document.querySelector(`[aria-label="Sort: ${from}"]`));
        await click([...document.querySelectorAll('button')].find((button) => button.textContent === to) ?? null);
    };

    expect(titles(page.container)).toEqual(['Alpha', 'Bravo', 'Charlie']);
    await choose('A to Z', 'Z to A');
    expect(titles(page.container)).toEqual(['Charlie', 'Bravo', 'Alpha']);
    await choose('Z to A', 'Last post');
    expect(titles(page.container)).toEqual(['Charlie', 'Alpha', 'Bravo']);
    await choose('Last post', 'Most frequent');
    expect(titles(page.container)).toEqual(['Bravo', 'Charlie', 'Alpha']);
});
