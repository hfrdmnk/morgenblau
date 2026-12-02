import { GlobalRegistrator } from '@happy-dom/global-registrator';
import type { ErrorBag, Errors } from '@inertiajs/core';
import { afterAll, afterEach, expect, test } from 'bun:test';

GlobalRegistrator.register({ url: 'http://app.example.com/settings/import' });
const { act } = await import('react');
const { renderPage, answerVisits } = await import('../test/inertia');
const { useSourceImport } = await import('./use-source-import');
Object.assign(globalThis, { IS_REACT_ACT_ENVIRONMENT: true });

let cleanup = () => {};
afterEach(() => cleanup());
afterAll(() => GlobalRegistrator.unregister());

const sources = [
    { feedUrl: 'https://one.example.com/feed.xml', title: 'Example Publication' },
    { feedUrl: 'https://two.example.com/feed.xml', title: 'Example Video Channel' },
];

const upstreamError: Record<string, string> = { upstream_error: 'Could not read subscriptions from your PDS' };

function Probe() {
    const { state, prepare, startImport, cancel } = useSourceImport();
    return (
        <>
            <button onClick={() => void startImport({ sources, warnings: [] })}>Import</button>
            <button onClick={() => void prepare('skyreader')}>Prepare</button>
            {state.kind === 'done' && (
                <button
                    onClick={() => void startImport({ sources: state.outcome.remaining, warnings: [] }, state.outcome)}
                >
                    Retry
                </button>
            )}
            <button onClick={cancel}>Done</button>
            <output>{JSON.stringify(state)}</output>
        </>
    );
}

test('the saved receipt stays open and a partial retry retains all confirmed sources for collection feedback', async () => {
    const { container, unmount } = await renderPage(() => <Probe />, { url: '/settings/import' });
    cleanup = unmount;
    let calls = 0;
    answerVisits((page) => ({
        ...page,
        flash: {
            imported: {
                added: 1,
                updated: 0,
                unchanged: 0,
                failures: ++calls === 1 ? [{ feedUrl: sources[1].feedUrl, message: 'Unavailable' }] : [],
            },
        },
    }));
    await act(async () => container.querySelector('button')!.click());
    const first = JSON.parse(container.querySelector('output')!.textContent!);
    expect(first.kind).toBe('done');
    expect(first.outcome.imported).toEqual([sources[0]]);
    await act(async () =>
        Array.from(container.querySelectorAll('button'))
            .find((button) => button.textContent === 'Retry')!
            .click(),
    );
    const retried = JSON.parse(container.querySelector('output')!.textContent!);
    expect(retried.kind).toBe('done');
    expect(retried.outcome.added).toBe(2);
    expect(retried.outcome.imported).toEqual(sources);
    expect(retried.outcome.remaining).toEqual([]);
    await act(async () =>
        Array.from(container.querySelectorAll('button'))
            .find((button) => button.textContent === 'Done')!
            .click(),
    );
    expect(JSON.parse(container.querySelector('output')!.textContent!).kind).toBe('idle');
});

test('a failed preparation stays on screen for the provider that failed until the next attempt', async () => {
    const { container, unmount } = await renderPage(() => <Probe />, { url: '/settings/import' });
    cleanup = unmount;
    let calls = 0;
    answerVisits((page) =>
        ++calls === 1
            ? {
                  ...page,
                  props: {
                      ...page.props,
                      errors: upstreamError as Errors & ErrorBag,
                  },
              }
            : { ...page, flash: { importPlan: { sources, warnings: [] } } },
    );
    const prepare = Array.from(container.querySelectorAll('button')).find(
        (button) => button.textContent === 'Prepare',
    )!;
    await act(async () => prepare.click());
    expect(JSON.parse(container.querySelector('output')!.textContent!)).toEqual({
        kind: 'failed',
        provider: 'skyreader',
        message: 'Could not read subscriptions from your PDS',
    });
    await act(async () => prepare.click());
    expect(JSON.parse(container.querySelector('output')!.textContent!).kind).toBe('confirm');
});
