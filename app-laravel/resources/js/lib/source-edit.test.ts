import { GlobalRegistrator } from '@happy-dom/global-registrator';
import { afterAll, afterEach, expect, test } from 'bun:test';

GlobalRegistrator.register({ url: 'http://app.example.com/' });
const { renderPage, visits } = await import('../test/inertia');
Object.assign(globalThis, { IS_REACT_ACT_ENVIRONMENT: true });
afterAll(() => GlobalRegistrator.unregister());

const {
    MAX_TAG_LENGTH,
    MAX_TAGS,
    MAX_TITLE_LENGTH,
    addTags,
    canAddTags,
    hasOverlongTag,
    editNewsletter,
    removeSource,
    resumeNewsletter,
    titleTooLong,
    unsubscribeNewsletter,
    deleteNewsletter,
} = await import('./source-edit');
type EditableSource = import('./source-edit').EditableSource;

const realFetch = globalThis.fetch;
let requests: { url: string; method: string; body: unknown }[] = [];

function record(status = 200) {
    requests = [];
    globalThis.fetch = Object.assign(
        async (url: Parameters<typeof fetch>[0], init?: RequestInit) => {
            requests.push({
                url: String(url),
                method: init?.method ?? 'GET',
                body: init?.body ? JSON.parse(String(init.body)) : undefined,
            });
            return status === 204 ? new Response(null, { status }) : Response.json({}, { status });
        },
        { preconnect: realFetch.preconnect },
    );
}

afterEach(() => {
    globalThis.fetch = realFetch;
});

const feed: EditableSource = { kind: 'feed', rkey: '3kexample', title: 'Example Publication', tags: ['tech'] };
const newsletter = {
    kind: 'newsletter',
    id: 'nl-1',
    title: 'Example Letter',
    tags: ['weekly', 'design'],
    stopped: false,
    canUnsubscribe: true,
} as const satisfies EditableSource;

test('a newsletter edit patches only the fields that changed', async () => {
    const page = await renderPage(() => null, { url: '/sources/newsletters/nl-1' });
    await editNewsletter(newsletter, { title: 'Example Renamed' });
    await editNewsletter(newsletter, { tags: [], primary: true });
    page.unmount();
    expect(visits).toEqual([
        { method: 'patch', url: '/sources/newsletters/nl-1', data: { title: 'Example Renamed' } },
        { method: 'patch', url: '/sources/newsletters/nl-1', data: { tags: [], primary: true } },
    ]);
});

test('removing deletes a feed but stops a newsletter, which unsubscribing or deleting removes', async () => {
    record(204);
    const page = await renderPage(() => null, { url: '/sources/newsletters/nl-1' });
    await removeSource(feed);
    await removeSource(newsletter);
    await resumeNewsletter({ ...newsletter, stopped: true });
    await unsubscribeNewsletter(newsletter);
    await deleteNewsletter(newsletter);
    page.unmount();
    expect(requests.map(({ method, url }) => `${method} ${url}`)).toEqual(['DELETE /api/subscriptions/3kexample']);
    expect(visits.map(({ method, url }) => `${method} ${url}`)).toEqual([
        'post /sources/newsletters/nl-1/stop',
        'delete /sources/newsletters/nl-1/stop',
        'post /sources/newsletters/nl-1/unsubscribe',
        'delete /sources/newsletters/nl-1',
    ]);
});

test('ids are encoded into the path', async () => {
    record();
    const page = await renderPage(() => null);
    await removeSource({ ...feed, rkey: 'a/b' });
    await editNewsletter({ ...newsletter, id: 'n/1' }, { primary: false });
    page.unmount();
    expect(requests.map(({ url }) => url)).toEqual(['/api/subscriptions/a%2Fb']);
    expect(visits.map(({ url }) => url)).toEqual(['/sources/newsletters/n%2F1']);
});

test('adding tags splits on commas, trims, and skips case-insensitive duplicates', () => {
    expect(addTags(['Tech'], ' news, tech ,, Design ')).toEqual(['Tech', 'news', 'Design']);
    expect(addTags(['Tech'], '   ')).toEqual(['Tech']);
});

type SubscriptionLexicon = {
    defs: {
        main: {
            record: {
                properties: {
                    tags: { maxLength: number; items: { maxGraphemes: number } };
                    title: { maxGraphemes: number };
                };
            };
        };
    };
};

test('the tag and title limits are the subscription lexicon’s, so the server never rejects what the sheet allowed', async () => {
    const lexicon = new URL('../../../lexicons/blue/morgen/feed/subscription.json', import.meta.url);
    const subscription: SubscriptionLexicon = await Bun.file(lexicon).json();
    const { tags, title } = subscription.defs.main.record.properties;
    expect([MAX_TAGS, MAX_TAG_LENGTH, MAX_TITLE_LENGTH]).toEqual([
        tags.maxLength,
        tags.items.maxGraphemes,
        title.maxGraphemes,
    ]);
});

test('length limits count code points, as the server does, not bytes or UTF-16 units', () => {
    expect(hasOverlongTag(`ok, ${'é'.repeat(64)}`)).toBe(false);
    expect(hasOverlongTag(`ok, ${'a'.repeat(65)} `)).toBe(true);
    expect(hasOverlongTag('🌍'.repeat(64))).toBe(false);
    expect(titleTooLong(` ${'x'.repeat(128)} `)).toBe(false);
    expect(titleTooLong('x'.repeat(129))).toBe(true);
});

test('adding tags stops at the record limit of ten', () => {
    const nine = Array.from({ length: 9 }, (_, i) => `tag${i}`);
    expect(addTags(nine, 'ten, eleven')).toEqual([...nine, 'ten']);
    expect(canAddTags(nine, 'ten')).toBe(true);
    expect(canAddTags([...nine, 'ten'], 'eleven')).toBe(false);
    expect(canAddTags(nine, `ok, ${'a'.repeat(65)}`)).toBe(false);
});
