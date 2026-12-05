import { GlobalRegistrator } from '@happy-dom/global-registrator';
import { afterAll, expect, jest, test } from 'bun:test';

GlobalRegistrator.register({ url: 'http://app.example.com/sources' });
jest.useFakeTimers();
const { act } = await import('react');
const { router } = await import('@inertiajs/react');
const { answerVisits, renderPage, visits } = await import('../test/inertia');
const { useSourcePolling } = await import('./use-source-polling');
Object.assign(globalThis, { IS_REACT_ACT_ENVIRONMENT: true });

afterAll(() => {
    jest.useRealTimers();
    GlobalRegistrator.unregister();
});

type Work = { pendingFetches: number; retrying: boolean };

function Probe({ pendingFetches, retrying }: Work) {
    useSourcePolling(pendingFetches, retrying, ['sources', 'pendingFetches']);
    return null;
}

async function reloadsWithin(ms: number, work: Work) {
    answerVisits((page) => ({ ...page, props: { ...page.props, ...work } }));
    await act(async () => router.reload());
    await act(async () => jest.advanceTimersByTime(0));
    const before = visits.length;
    await act(async () => jest.advanceTimersByTime(ms));
    return visits.length - before;
}

test('sources poll only while a fetch is pending or a feed is retrying', async () => {
    const { unmount } = await renderPage((props) => <Probe {...(props as Work)} />, {
        url: '/sources',
        props: { pendingFetches: 0, retrying: false },
    });

    expect(await reloadsWithin(60_000, { pendingFetches: 0, retrying: false })).toBe(0);
    expect(await reloadsWithin(60_000, { pendingFetches: 0, retrying: true })).toBe(4);
    expect(await reloadsWithin(5_000, { pendingFetches: 1, retrying: true })).toBe(5);
    expect(await reloadsWithin(60_000, { pendingFetches: 0, retrying: false })).toBe(0);

    unmount();
});
