import { GlobalRegistrator } from '@happy-dom/global-registrator';
import { afterAll, expect, test } from 'bun:test';

import { splitFootnotes } from './footnotes';

GlobalRegistrator.register({ url: 'http://app.example.com/' });
afterAll(() => GlobalRegistrator.unregister());

const POST = 'https://publication.example.com/posts/first/';

function split(html: string) {
    const { body, notes } = splitFootnotes(html);
    const template = document.createElement('template');
    template.innerHTML = body;
    return { content: template.content, notes };
}

const marks = (content: DocumentFragment) =>
    [...content.querySelectorAll('sup > a[data-footnote]')].map((ref) => ref.textContent);

test('a numbered list at the end leaves the post, and its numbers keep the notes', () => {
    const { content, notes } = split(
        `<p>One<sup id="fnref-1"><a href="${POST}#fn-1" rel="nofollow">1</a></sup>, two<sup id="fnref-2"><a href="${POST}#fn-2">2</a></sup>.</p>
<hr>
<ol>
<li id="fn-1"><p>First <a href="https://other.example.com/#part">source</a>.</p><a href="${POST}#fnref-1">↩</a></li>
<li id="fn-2"><p>Second.</p><p>More.</p><p><a href="${POST}#fnref-2">↩</a></p></li>
</ol>`,
    );

    expect(marks(content)).toEqual(['1', '2']);
    expect([...content.children].map(({ localName }) => localName)).toEqual(['p']);
    expect(content.querySelector('a[href]')).toBeNull();
    expect(notes).toEqual([
        '<p>First <a href="https://other.example.com/#part">source</a>.</p>',
        '<p>Second.</p><p>More.</p>',
    ]);
});

test('a Substack note goes with the link that names it, and its number is raised like any other', () => {
    const { content, notes } = split(
        `<p>One<a id="footnote-anchor-1" href="#footnote-1">1</a>.</p><p></p>
<div><a id="footnote-1" href="#footnote-anchor-1">1</a><div><p>First.</p></div></div>
<p>About the author.</p>`,
    );

    expect(marks(content)).toEqual(['1']);
    expect([...content.children].map(({ textContent }) => textContent)).toEqual(['One1.', 'About the author.']);
    expect(notes).toEqual(['<div><p>First.</p></div>']);
});

test('the list’s heading and wrapper leave with it, and brackets leave the numbers', () => {
    const { content, notes } = split(
        `<p>One<sup><a id="ref-a" href="#note-a">[1]</a></sup></p>
<section><h2>Footnotes</h2><ol><li id="note-a">First. <a href="#ref-a">↩</a></li></ol></section>`,
    );

    expect(marks(content)).toEqual(['1']);
    expect(content.textContent.trim()).toBe('One1');
    expect(notes).toEqual(['First.']);
});

test('a note cited twice opens from both numbers', () => {
    const { content, notes } = split(
        `<p>One<sup id="r1"><a href="#n1">1</a></sup> and again<sup id="r2"><a href="#n1">1</a></sup>.</p>
<ol><li id="n1">First. <a href="#r1">↩</a> <a href="#r2">↩</a></li></ol>`,
    );

    expect(marks(content)).toEqual(['1', '1']);
    expect(content.querySelector('ol')).toBeNull();
    expect(notes).toEqual(['First.', 'First.']);
});

test('links that are not footnotes leave the post as it was', () => {
    const posts = [
        '<p><a id="toc-1" href="#part-1">Part one</a></p><h2 id="part-1"><a href="#toc-1">Part one</a></h2><p>Text.</p>',
        '<div id="top"><p><a href="#part-1">1</a></p><div id="part-1"><p>Text.</p><a href="#top">Top</a></div></div>',
        '<p>One<sup id="r1"><a href="#n1">1</a></sup></p><ol><li id="n1">No way back.</li></ol>',
        `<p>One<sup id="r1"><a href="${POST}#n1">1</a></sup></p>`,
        '<p>One<a id="r1" href="#n1">1</a> and <a id="n1" href="#r1">1</a> in the same paragraph.</p>',
    ];
    for (const html of posts) expect(splitFootnotes(html)).toEqual({ body: html, notes: [] });
});
