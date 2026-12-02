import { GlobalRegistrator } from '@happy-dom/global-registrator';
import { afterAll, afterEach, expect, spyOn, test } from 'bun:test';
import { toast } from 'sonner';

GlobalRegistrator.register({ url: 'http://app.example.com/' });
const notices: string[] = [];
const info = spyOn(toast, 'info').mockImplementation((message) => notices.push(String(message)));
const { act } = await import('react');
const { useEntrySteps } = await import('./use-entry-steps');
const { useAppLocation, useSearch } = await import('./use-app-location');
const { renderPage, settle, visits } = await import('../test/inertia');

Object.assign(globalThis, { IS_REACT_ACT_ENVIRONMENT: true });
const realFetch = globalThis.fetch;
let unmount = () => {};
afterEach(() => {
    act(() => unmount());
    globalThis.fetch = realFetch;
    notices.length = 0;
});
afterAll(() => {
    info.mockRestore();
    GlobalRegistrator.unregister();
});

function Reader() {
    const [location] = useAppLocation();
    const slug = location.replace('/entry/', '');
    const from = new URLSearchParams(useSearch()).get('from');
    useEntrySteps(slug, from);
    return null;
}

async function open(href: string, respond: (path: string, call: number) => unknown) {
    const requested: string[] = [];
    globalThis.fetch = Object.assign(
        async (input: RequestInfo | URL) => {
            const path = String(input);
            requested.push(path);
            return Response.json(await respond(path, requested.length));
        },
        { preconnect: realFetch.preconnect },
    );
    const page = await renderPage(() => <Reader />, { url: href });
    unmount = () => {
        page.unmount();
        unmount = () => {};
    };
    return requested;
}

async function press(key: string) {
    await act(async () => {
        window.dispatchEvent(new KeyboardEvent('keydown', { key }));
    });
    await settle();
}

const here = () => window.location.pathname + window.location.search;

test('Right and Left step through the digest day the entry came from', async () => {
    const requested = await open('/entry/b?from=2026-10-14', () => ({
        date: '2026-10-14',
        hasActiveJob: false,
        entries: [{ entrySlug: 'a' }, { entrySlug: 'b' }, { entrySlug: 'c' }],
    }));

    await press('ArrowRight');
    expect(here()).toBe('/entry/c?from=2026-10-14');
    await press('ArrowRight');
    expect(here()).toBe('/entry/c?from=2026-10-14');
    expect(notices).toEqual(['No next post in this digest']);
    await press('k');
    await press('k');
    expect(here()).toBe('/entry/a?from=2026-10-14');
    await press('j');
    expect(here()).toBe('/entry/b?from=2026-10-14');
    expect(requested).toHaveLength(2);
    expect(requested[0]).toStartWith('/entries?from=2026-10-14&timezone=');
});

test('an entry opened from a newsletter steps through that newsletter, and stops at its first issue', async () => {
    const requested = await open('/entry/second?from=%2Fsources%2Fnewsletters%2Fnl_example', () => [
        { entrySlug: 'first' },
        { entrySlug: 'second' },
    ]);

    await press('ArrowLeft');
    expect(here()).toBe('/entry/first?from=%2Fsources%2Fnewsletters%2Fnl_example');
    await press('ArrowLeft');
    expect(notices).toEqual(['No previous post from this source']);
    expect(requested.map((path) => path.split('&')[0])).toEqual([
        '/entries?from=%2Fsources%2Fnewsletters%2Fnl_example',
        '/entries?from=%2Fsources%2Fnewsletters%2Fnl_example',
    ]);
});

test('an entry collected after the list was loaded is still reached', async () => {
    const digest = (slugs: string[]) => ({
        date: '2026-10-14',
        hasActiveJob: false,
        entries: slugs.map((entrySlug) => ({ entrySlug })),
    });
    const requested = await open('/entry/a?from=2026-10-14', (_, call) =>
        digest(call === 1 ? ['a', 'b'] : ['a', 'b', 'c']),
    );

    await press('j');
    await press('j');
    expect(here()).toBe('/entry/c?from=2026-10-14');
    expect(requested).toHaveLength(2);
    expect(notices).toEqual([]);
});

test('presses made while the list loads each move one entry', async () => {
    await open('/entry/a?from=2026-10-14', async () => {
        await Bun.sleep(30);
        return {
            date: '2026-10-14',
            hasActiveJob: false,
            entries: [{ entrySlug: 'a' }, { entrySlug: 'b' }, { entrySlug: 'c' }],
        };
    });

    await act(async () => {
        window.dispatchEvent(new KeyboardEvent('keydown', { key: 'j' }));
        window.dispatchEvent(new KeyboardEvent('keydown', { key: 'j' }));
        await Bun.sleep(80);
    });
    await settle();
    expect(here()).toBe('/entry/c?from=2026-10-14');
    expect(visits.map(({ url }) => url)).toEqual(['/entry/b?from=2026-10-14', '/entry/c?from=2026-10-14']);
});
