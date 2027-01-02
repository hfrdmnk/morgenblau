import { GlobalRegistrator } from '@happy-dom/global-registrator';
import { afterAll, describe, expect, test } from 'bun:test';

import { hasNewReaderContent, httpURL, readerBody, readerContentURL, readerMetadata, youtubeID } from './reader';

GlobalRegistrator.register({ url: 'http://app.example.com/' });
afterAll(() => GlobalRegistrator.unregister());

test('a stored entry loads its images through the proxy with the raw src, and still resolves links', () => {
    const body = '<p><a href="/about">About</a><img src="../img/chart.png?a=1&amp;b=2" alt="Chart"></p>';
    const template = document.createElement('template');
    template.innerHTML = readerBody({
        entrySlug: 'abc123',
        url: 'https://publication.example.com/posts/a',
        contentType: 'blogpost',
        body,
    });
    expect(template.content.querySelector('img')?.getAttribute('src')).toBe(
        '/api/entries/abc123/images?src=..%2Fimg%2Fchart.png%3Fa%3D1%26b%3D2',
    );
    expect(template.content.querySelector('a')?.getAttribute('href')).toBe('https://publication.example.com/about');

    template.innerHTML = readerBody({ url: 'https://publication.example.com/posts/a', contentType: 'blogpost', body });
    expect(template.content.querySelector('img')?.getAttribute('src')).toBe(
        'https://publication.example.com/img/chart.png?a=1&b=2',
    );
});

test('posts of the same feed open in the reader, every other web link in a new tab', () => {
    const links = (entry: Partial<Parameters<typeof readerBody>[0]>) => {
        const template = document.createElement('template');
        template.innerHTML = readerBody(
            {
                entrySlug: 'abc123',
                url: 'https://notes.example.com/posts/a',
                contentType: 'blogpost',
                body: '',
                ...entry,
            },
            '2026-10-14',
        );
        return [...template.content.querySelectorAll('a')].map((link) =>
            [link.getAttribute('href'), link.getAttribute('target'), link.getAttribute('rel')]
                .filter(Boolean)
                .join(' '),
        );
    };
    const newTab = '_blank noopener noreferrer';

    expect(
        links({
            links: { 'b?x=1&y=2': 'def456' },
            body: `<p id="fn1"><a href="b?x=1&amp;y=2">Same feed</a><a href="/about" target="_self">Same site</a>
                <a href="https://other.example/c" rel="nofollow">Another site</a><a href="#fn1">Note</a>
                <a href="https://notes.example.com/posts/a#fn1">Absolute note</a>
                <a href="https://notes.example.com/posts/a/#fn1">Note with a slash</a><a href="constructor">Page</a>
                <a href="https://notes.example.com/posts/a#more">Read more</a><a href="mailto:writer@example.com">Mail</a></p>`,
        }),
    ).toEqual([
        '/entry/def456?from=2026-10-14',
        `https://notes.example.com/about ${newTab}`,
        `https://other.example/c ${newTab}`,
        '#fn1',
        '#fn1',
        '#fn1',
        `https://notes.example.com/posts/constructor ${newTab}`,
        `https://notes.example.com/posts/a#more ${newTab}`,
        'mailto:writer@example.com',
    ]);
    expect(links({ contentType: 'newsletter', body: '<a href="https://other.example/c">Web</a>' })).toEqual([
        `https://other.example/c ${newTab}`,
    ]);
});

test('a link that leaves the reader carries an icon after its last text, a link without text none', () => {
    const template = document.createElement('template');
    template.innerHTML = readerBody({
        entrySlug: 'abc123',
        url: 'https://notes.example.com/posts/a',
        contentType: 'blogpost',
        links: { '/b': 'def456' },
        body: `<p id="n"><a href="/b">Post</a><a href="#n">Note</a><a href="/c">Site <em>page</em> </a>
            <a href="mailto:writer@example.com">Mail</a><a href="/d"><img src="/d.png"></a></p>`,
    });

    const marked = [...template.content.querySelectorAll('.external-mark')].map(
        ({ previousSibling }) => previousSibling,
    );
    expect(marked.map((text) => text?.textContent)).toEqual(['page', 'Mail']);
});

test('feed media images lead a stored entry only when its body shows no image of its own', () => {
    const entry = {
        entrySlug: 'abc123',
        url: 'https://photos.example.com/albums/autumn/',
        contentType: 'blogpost',
        metadata: '{"images":["https://photos.example.com/p/a_m.jpg","https://photos.example.com/p/b_m.jpg"]}',
    };
    const template = document.createElement('template');
    template.innerHTML = readerBody({ ...entry, body: '<p>118 photos</p>' });
    expect([...template.content.children].map((element) => element.localName)).toEqual(['img', 'img', 'p']);
    expect(template.content.querySelector('img')?.getAttribute('src')).toBe(
        '/api/entries/abc123/images?src=https%3A%2F%2Fphotos.example.com%2Fp%2Fa_m.jpg',
    );
    expect(readerBody({ ...entry, body: null })).toContain('a_m.jpg');

    template.innerHTML = readerBody({ ...entry, body: '<p>Hi</p><img src="https://photos.example.com/p/a_l.jpg">' });
    expect(template.content.querySelectorAll('img')).toHaveLength(1);
    expect(readerBody({ ...entry, contentType: 'video', body: '<p>Hi</p>' })).toBe('<p>Hi</p>');
});

test('newsletter body keeps private app asset URLs and blocked images unchanged', () => {
    const body = '<img src="/api/newsletter-assets/example-id"><img alt="Blocked image">';
    expect(
        readerBody({
            url: 'https://publisher.example/newsletter',
            contentType: 'newsletter',
            body,
        }),
    ).toBe(body);
});

test('feed content URLs resolve against the article without moving local fragments', () => {
    const base = 'https://publisher.example/posts/morning';
    expect(readerContentURL('/images/chart.png', base)).toBe('https://publisher.example/images/chart.png');
    expect(readerContentURL('next', base)).toBe('https://publisher.example/posts/next');
    expect(readerContentURL('../images/chart.png', base)).toBe('https://publisher.example/images/chart.png');
    expect(readerContentURL('//media.example/chart.png', base)).toBe('https://media.example/chart.png');
    expect(readerContentURL('#section', base)).toBe('#section');
    expect(readerContentURL('mailto:writer@example.com', base)).toBe('mailto:writer@example.com');
    expect(readerContentURL('https://other.example/article', base)).toBe('https://other.example/article');
});

test('extraction must return nonempty content different from the existing body', () => {
    const summary = '<p>A short summary.</p>';
    expect(hasNewReaderContent(summary, summary)).toBe(false);
    expect(hasNewReaderContent(summary, ` ${summary}\n`)).toBe(false);
    expect(hasNewReaderContent(summary, ' ')).toBe(false);
    expect(hasNewReaderContent(summary, null)).toBe(false);
    expect(hasNewReaderContent(null, '<p>Full article.</p>')).toBe(true);
    expect(hasNewReaderContent(summary, '<p>A longer article.</p>')).toBe(true);
});

describe('reader source URLs', () => {
    test('only allows absolute web URLs', () => {
        expect(httpURL('https://publisher.example/article')).toBe('https://publisher.example/article');
        for (const url of ['javascript:alert(1)', 'data:text/html,hi', '//publisher.example', '', undefined]) {
            expect(httpURL(url)).toBeNull();
        }
    });

    test('recognizes YouTube watch, short, and embed links on exact hosts', () => {
        for (const url of [
            'https://www.youtube.com/watch?v=AbCdEf123_-&t=20',
            'https://youtu.be/AbCdEf123_-',
            'https://m.youtube.com/shorts/AbCdEf123_-',
            'https://www.youtube-nocookie.com/embed/AbCdEf123_-',
        ])
            expect(youtubeID(url)).toBe('AbCdEf123_-');
        for (const url of [
            'https://youtube.com.evil.example/watch?v=AbCdEf123_-',
            'https://notyoutube.com/watch?v=AbCdEf123_-',
            'https://youtube.com/watch?v=bad',
            'https://youtube.com/channel/AbCdEf123_-',
            'javascript:alert(1)',
        ])
            expect(youtubeID(url)).toBeNull();
    });
});

test('metadata tolerates malformed JSON and rejects non-video or unsafe enclosures', () => {
    expect(readerMetadata('{')).toEqual({});
    expect(readerMetadata('null')).toEqual({});
    expect(readerMetadata('{"author":42,"enclosure":{"url":"javascript:alert(1)","type":"video/mp4"}}')).toEqual({});
    expect(readerMetadata('{"enclosure":{"url":"https://media.example/a.mp3","type":"audio/mpeg"}}')).toEqual({});
    expect(
        readerMetadata(
            '{"author":"Example Writer","enclosure":{"url":"https://media.example/a.mp4","type":"video/mp4"}}',
        ),
    ).toEqual({
        author: 'Example Writer',
        video: { url: 'https://media.example/a.mp4', type: 'video/mp4' },
    });
    expect(readerMetadata('{"enclosure":{"url":"https://media.example/a.mp4","type":"Video/MP4"}}')).toEqual({
        video: { url: 'https://media.example/a.mp4', type: 'video/mp4' },
    });
});
