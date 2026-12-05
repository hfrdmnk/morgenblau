import { GlobalRegistrator } from '@happy-dom/global-registrator';
import { afterAll, expect, test } from 'bun:test';

GlobalRegistrator.register({ url: 'http://app.example.com/' });
const { act } = await import('react');
const { Link } = await import('./link');
const { usePage } = await import('@inertiajs/react');
const { answerVisits, reader, renderPage, settle } = await import('../../test/inertia');
Object.assign(globalThis, { IS_REACT_ACT_ENVIRONMENT: true });

afterAll(() => GlobalRegistrator.unregister());

test('only same-tab app paths go through the router; a new-tab or protocol-relative link keeps the browser default', async () => {
    const routed: Record<string, boolean> = {};
    const record = (event: MouseEvent) => {
        const anchor = (event.target as Element).closest('a')!;
        routed[anchor.textContent!] = event.defaultPrevented;
        event.preventDefault();
    };
    window.addEventListener('click', record);
    let cleanup = () => {};
    try {
        const { container, unmount } = await renderPage(() => (
            <>
                <Link href="/sources">same tab</Link>
                <Link href="/entries/example" rel="noopener noreferrer" target="_blank">
                    new tab
                </Link>
                <Link href="//cdn.example.com/feed.xml">protocol-relative</Link>
            </>
        ));
        cleanup = unmount;
        for (const label of ['same tab', 'new tab', 'protocol-relative']) {
            const anchor = [...container.querySelectorAll('a')].find((link) => link.textContent === label)!;
            await act(async () => {
                anchor.dispatchEvent(new MouseEvent('click', { bubbles: true, cancelable: true, button: 0 }));
            });
        }
        await settle();
        expect(routed).toEqual({ 'same tab': true, 'new tab': false, 'protocol-relative': false });
        expect(window.location.pathname).toBe('/sources');
    } finally {
        window.removeEventListener('click', record);
        cleanup();
    }
});

test('a link to another page shows that page before the server answers, with its route and the reader', async () => {
    let answer = () => {};
    function Shown({ slug }: { slug?: string }) {
        const { component, props } = usePage();
        return <output>{[component, slug ?? 'no slug', props.auth.user?.handle].join(' ')}</output>;
    }
    const { container, unmount } = await renderPage(
        (props) => (
            <>
                <Shown slug={props.slug as string | undefined} />
                <Link href="/entry/example%20post?from=2026-10-14">open</Link>
            </>
        ),
        { url: '/', user: reader },
    );
    try {
        answerVisits((page) => new Promise((resolve) => (answer = () => resolve(page))));
        await act(async () => container.querySelector('a')!.click());
        await settle();
        expect(container.querySelector('output')!.textContent).toBe('Entries/Show example post reader.example');
        expect(window.location.pathname).toBe('/entry/example%20post');
        await act(async () => answer());
        await settle();
    } finally {
        unmount();
    }
});
