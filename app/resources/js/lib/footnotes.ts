const MARK = /^\[?(\d+|[a-z]|[*†‡§¶]+)\]?$/i;
const LIST_HEADING = /^(foot|end)?notes:?$/i;
const MEDIA = 'img, video';

type Footnote = { ref: HTMLAnchorElement; target: Element; note: Element; backlinks: HTMLAnchorElement[] };

export function splitFootnotes(html: string): { body: string; notes: string[] } {
    const template = document.createElement('template');
    template.innerHTML = html;
    const footnotes = findFootnotes(template.content);
    if (!footnotes.length) return { body: html, notes: [] };

    footnotes.forEach(({ ref }, index) => markRef(ref, index));
    for (const { note, backlinks } of footnotes) for (const link of backlinks) removeBacklink(link, note);
    const notes = footnotes.map(({ note }) => note.innerHTML.trim());
    for (const note of new Set(footnotes.map(({ note }) => note))) removeWithHeading(note);
    return { body: template.innerHTML, notes };
}

function findFootnotes(content: DocumentFragment): Footnote[] {
    const byID = new Map([...content.querySelectorAll('[id]')].map((element) => [element.id, element]));
    const linked = (link: HTMLAnchorElement) => byID.get(link.getAttribute('href')!.split('#')[1]!);

    const found = [...content.querySelectorAll<HTMLAnchorElement>('a[href*="#"]')].flatMap((ref) => {
        const mark = ref.textContent.trim();
        const target = linked(ref);
        if (!MARK.test(mark) || !target || !isBefore(ref, target)) return [];
        const note = noteAround(target);
        if (!note || note.contains(ref)) return [];
        const backlinks = [...note.querySelectorAll<HTMLAnchorElement>('a[href*="#"]')].filter((link) => {
            const source = linked(link);
            return source?.contains(ref) && source.textContent.trim() === mark;
        });
        return backlinks.length ? [{ ref, target, note, backlinks }] : [];
    });
    return found.filter(({ note, target }) => found.every((other) => other.note !== note || other.target === target));
}

function isBefore(first: Node, second: Node): boolean {
    return Boolean(first.compareDocumentPosition(second) & Node.DOCUMENT_POSITION_FOLLOWING);
}

function noteAround(target: Element): Element | null {
    return target.matches('a, sup') ? target.parentElement && noteAround(target.parentElement) : target;
}

function markRef(ref: HTMLAnchorElement, index: number) {
    const mark = MARK.exec(ref.textContent.trim())![1]!;
    ref.textContent = mark;
    for (const name of ['href', 'target', 'rel']) ref.removeAttribute(name);
    const attributes = {
        'data-footnote': String(index),
        role: 'button',
        tabindex: '0',
        'aria-expanded': 'false',
        'aria-label': `Footnote ${mark}`,
    };
    for (const [name, value] of Object.entries(attributes)) ref.setAttribute(name, value);
    if (ref.closest('sup')) return;
    const sup = document.createElement('sup');
    ref.replaceWith(sup);
    sup.append(ref);
}

function removeBacklink(link: Element, note: Element) {
    const parent = link.parentElement;
    link.remove();
    if (parent && parent !== note && !hasContent(parent)) removeBacklink(parent, note);
}

function removeWithHeading(element: Element) {
    const { parentElement: parent, previousElementSibling: before } = element;
    element.remove();
    if (before && introducesList(before)) removeWithHeading(before);
    else if (parent && !hasContent(parent)) removeWithHeading(parent);
}

function introducesList(element: Element): boolean {
    return !hasContent(element) || (element.matches('h1, h2, h3, h4, h5, h6') && LIST_HEADING.test(textOf(element)));
}

function hasContent(element: Element): boolean {
    return Boolean(textOf(element)) || element.matches(MEDIA) || element.querySelector(MEDIA) !== null;
}

function textOf(element: Element): string {
    return element.textContent.trim();
}

const SAME_LINE = 8;
const CLOSING_PUNCTUATION = /^[\p{Pe}\p{Pf}\p{Po}]+/u;

export function toggleFootnote(ref: HTMLElement, notes: string[]) {
    if (isOpen(ref)) return closeFootnote(ref);
    const line = ref.getBoundingClientRect().top;
    for (const other of ref.closest('[data-slot="reader-body"]')!.querySelectorAll<HTMLElement>(OPEN))
        if (!cardOf(other).contains(ref) && Math.abs(other.getBoundingClientRect().top - line) < SAME_LINE)
            closeFootnote(other);

    const card = document.createElement('div');
    card.className = 'footnote';
    card.id = `open-footnote-${ref.dataset.footnote}`;
    card.setAttribute('role', 'note');
    card.setAttribute('aria-label', ref.getAttribute('aria-label')!);
    const clip = document.createElement('div');
    const note = document.createElement('div');
    note.innerHTML = notes[Number(ref.dataset.footnote)]!;
    clip.append(note);
    card.append(clip);
    endOfWord(ref.closest('sup')!).after(card);
    ref.setAttribute('aria-expanded', 'true');
    ref.setAttribute('aria-controls', card.id);
    placeFootnote(ref);
}

const OPEN = '[data-footnote][aria-expanded="true"]';

export function isOpen(ref: HTMLElement): boolean {
    return ref.matches(OPEN);
}

export function placeFootnotes(body: HTMLElement) {
    for (const ref of body.querySelectorAll<HTMLElement>(OPEN)) placeFootnote(ref);
}

function endOfWord(sup: Element): ChildNode {
    const text = sup.nextSibling;
    const punctuation = text instanceof Text && CLOSING_PUNCTUATION.exec(text.data);
    if (!punctuation) return sup;
    text.splitText(punctuation[0].length);
    return text;
}

function cardOf(ref: HTMLElement): HTMLElement {
    return document.getElementById(ref.getAttribute('aria-controls')!)!;
}

function placeFootnote(ref: HTMLElement) {
    const card = cardOf(ref);
    const mark = ref.getBoundingClientRect();
    const box = card.getBoundingClientRect();
    card.style.setProperty('--footnote-x', `${mark.left + mark.width / 2 - box.left}px`);
    card.toggleAttribute('data-last', box.bottom >= card.parentElement!.getBoundingClientRect().bottom - 1);
}

function closeFootnote(ref: HTMLElement) {
    const card = cardOf(ref);
    const paragraph = card.parentElement!;
    ref.setAttribute('aria-expanded', 'false');
    ref.removeAttribute('aria-controls');
    card.removeAttribute('id');
    card.setAttribute('data-closing', '');
    void Promise.allSettled(card.getAnimations().map(({ finished }) => finished)).then(() => {
        card.remove();
        paragraph.normalize();
    });
}
