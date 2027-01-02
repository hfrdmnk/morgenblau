import { useEffect, useMemo, useRef, type KeyboardEvent, type MouseEvent, type SyntheticEvent } from 'react';

import { ReaderBody } from '@/components/ui/reader-body';
import { useReaderFont } from '@/hooks/use-reader-font';
import { isOpen, placeFootnotes, splitFootnotes, toggleFootnote } from '@/lib/footnotes';

export function PostBody({ html, onClick }: { html: string; onClick?: (event: MouseEvent) => void }) {
    const [font] = useReaderFont();
    const element = useRef<HTMLDivElement>(null);
    const { body, notes } = useMemo(() => splitFootnotes(html), [html]);
    const content = useMemo(() => ({ __html: body }), [body]);

    useEffect(() => {
        const place = () => placeFootnotes(element.current!);
        window.addEventListener('resize', place);
        return () => window.removeEventListener('resize', place);
    }, []);

    function toggle(event: SyntheticEvent) {
        const ref = footnoteAt(event);
        if (ref) toggleFootnote(ref, notes);
    }

    function onKeyDown(event: KeyboardEvent) {
        const ref = footnoteAt(event);
        if (!ref) return;
        if (event.key === 'Enter' || event.key === ' ') {
            event.preventDefault();
            toggleFootnote(ref, notes);
        } else if (event.key === 'Escape' && isOpen(ref)) {
            event.stopPropagation();
            toggleFootnote(ref, notes);
        }
    }

    return (
        <ReaderBody
            dangerouslySetInnerHTML={content}
            data-font={font}
            onClick={(event) => {
                toggle(event);
                onClick?.(event);
            }}
            onKeyDown={onKeyDown}
            ref={element}
        />
    );
}

function footnoteAt({ target }: SyntheticEvent): HTMLElement | null {
    return target instanceof Element ? target.closest<HTMLElement>('[data-footnote]') : null;
}
