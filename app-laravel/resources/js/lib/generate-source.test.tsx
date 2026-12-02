import { GlobalRegistrator } from '@happy-dom/global-registrator';
import { afterAll, afterEach, beforeEach, expect, test } from 'bun:test';

GlobalRegistrator.register({ url: 'http://app.example.com/sources' });
const { act } = await import('react');
const { http } = await import('@inertiajs/react');
const { renderPage } = await import('../test/inertia');
const { ApiError } = await import('./api');
const { anchorError, canRetryGeneration, generateSource, generationError } = await import('./add-source');

Object.assign(globalThis, { IS_REACT_ACT_ENVIRONMENT: true });

type Answer = ({ generated: unknown } | { errors: Record<string, string> }) & { status?: number };

const posted: { method: string; url: string; data: unknown; bag: string }[] = [];
let answer: () => Answer | Promise<Answer> = () => ({ errors: {} });
const inertia = http.getClient();
http.setClient({
    async request(config) {
        const url = new URL(config.url, window.location.href);
        if (url.pathname !== '/web-sources') return inertia.request(config);
        posted.push({
            method: config.method,
            url: url.pathname,
            data: config.data,
            bag: String(config.headers?.['X-Inertia-Error-Bag']),
        });
        const reply = await answer();
        const back = await inertia.request({ ...config, method: 'get', url: window.location.href, data: undefined });
        const page = JSON.parse(back.data);
        return {
            ...back,
            status: reply.status ?? back.status,
            data: JSON.stringify(
                'generated' in reply
                    ? { ...page, flash: { generated: reply.generated } }
                    : { ...page, props: { ...page.props, errors: { generateFeed: reply.errors } } },
            ),
        };
    },
});

let unmount = () => {};

beforeEach(async () => {
    posted.length = 0;
    const page = await renderPage(() => null);
    unmount = page.unmount;
});

afterEach(() => unmount());

afterAll(() => GlobalRegistrator.unregister());

const generated = {
    id: 'abc',
    feedUrl: 'https://app.example.com/feed/abc',
    title: 'Example Publication',
    siteUrl: 'https://news.example.com/',
    health: 'ok' as const,
    healthReason: '',
    needsAnchor: false,
    items: [{ url: 'https://news.example.com/posts/first', title: 'First post', date: '2026-10-09T08:00:00Z' }],
    itemCount: 12,
};

async function generating(anchor?: string, input = 'https://news.example.com/') {
    let result: unknown;
    await act(async () => {
        result = await generateSource(input, anchor, new AbortController().signal).catch((error: unknown) => error);
    });
    return result;
}

test('generating a feed posts the page, and the post the reader pointed at, and reads the flashed preview', async () => {
    answer = () => ({ generated });
    expect(await generating()).toEqual(generated);
    await generating(' news.example.com/posts/first ');
    expect(posted).toEqual([
        { method: 'post', url: '/web-sources', data: { url: 'https://news.example.com/' }, bag: 'generateFeed' },
        {
            method: 'post',
            url: '/web-sources',
            data: { url: 'https://news.example.com/', anchorUrl: 'https://news.example.com/posts/first' },
            bag: 'generateFeed',
        },
    ]);
});

test('generation takes the page as the reader typed it', async () => {
    answer = () => ({ generated });
    await generating(undefined, '  news.example.com/blog ');
    expect(posted.map((post) => post.data)).toEqual([{ url: 'https://news.example.com/blog' }]);
});

test('a pointed-at post must be a web address before anything is generated', async () => {
    expect(await generating('javascript:alert(1)')).toEqual(new Error('Enter the address of one post on that page.'));
    expect(posted).toEqual([]);
});

test('a setup still in flight reads as a short wait that can be tried again', async () => {
    answer = () => ({ errors: { setup_in_flight: 'Morgenblau is still generating your last feed.' } });
    const inFlight = await generating();
    expect(inFlight).toBeInstanceOf(ApiError);
    expect(generationError(inFlight)).toBe('Your last feed is still being generated. Try again in a moment.');
    expect(canRetryGeneration(inFlight)).toBe(true);
    expect(anchorError(inFlight)).toEqual({
        message: 'Your last feed is still being generated. Try again in a moment.',
        invalid: false,
    });
});

test('a long limit reads calmly and is not offered again at once', async () => {
    answer = () => ({ errors: { rate_limited: 'You’ve generated a lot of feeds recently.' } });
    const limited = await generating();
    expect(generationError(limited)).toBe('You’ve generated a lot of feeds recently. Try again later.');
    expect(canRetryGeneration(limited)).toBe(false);
    expect(anchorError(limited)).toEqual({
        message: 'You’ve generated a lot of feeds recently. Try again later.',
        invalid: false,
    });
});

test('each failure the server names reads as the same cause as before', async () => {
    for (const [code, message, status, retry] of [
        ['url', 'Enter a web address that starts with http:// or https://', 400, false],
        [
            'browser_built',
            'This site builds its post list in the browser, so Morgenblau can’t follow it yet.',
            422,
            false,
        ],
        ['upstream_error', 'Couldn’t read that page.', 502, true],
        ['unavailable', 'Feed generation isn’t available right now.', 503, false],
        ['internal_error', 'Couldn’t generate a feed. Try again.', 500, true],
    ] as const) {
        answer = () => ({ errors: { [code]: 'Server copy' } });
        const failure = await generating();
        expect(failure).toMatchObject({ status, code: code === 'url' ? 'invalid_request' : code });
        expect(code === 'url' ? anchorError(failure).message : generationError(failure)).toBe(
            code === 'url' ? 'Enter the address of one post on that page.' : message,
        );
        expect(canRetryGeneration(failure)).toBe(retry);
    }
});

test('a dialog opened over an error page still reads the preview and the failures the server flashed', async () => {
    answer = () => ({ generated, status: 404 });
    expect(await generating()).toEqual(generated);
    answer = () => ({ errors: { upstream_error: 'Couldn’t read that page' }, status: 404 });
    expect(await generating()).toMatchObject({ status: 502, code: 'upstream_error' });
});

test('closing the dialog cancels the request', async () => {
    let release = () => {};
    answer = () => new Promise((resolve) => (release = () => resolve({ generated })));
    const controller = new AbortController();
    let result: unknown;
    const pending = generateSource('https://news.example.com/', undefined, controller.signal).catch(
        (error: unknown) => (result = error),
    );
    await act(async () => {
        await new Promise((resolve) => setTimeout(resolve, 0));
        controller.abort();
        release();
        await pending;
    });
    expect(result).toBeInstanceOf(DOMException);
});
