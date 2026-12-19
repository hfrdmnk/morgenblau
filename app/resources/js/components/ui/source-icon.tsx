import { useState } from 'react';

const SIZES = {
    md: 'size-4 shrink-0 rounded-sm object-cover',
    '2xl': 'size-6 shrink-0 rounded-sm object-cover',
    tile: 'size-10 shrink-0 rounded-md object-cover',
};

function SourceIcon({ src, size = 'md' }: { src?: string | null; size?: keyof typeof SIZES }) {
    const [failed, setFailed] = useState<string | null>(null);
    if (!src || failed === src) {
        return size === 'tile' ? <span aria-hidden className="size-10 shrink-0 rounded-md bg-muted" /> : null;
    }
    return (
        <img
            alt=""
            data-slot="source-icon"
            className={SIZES[size]}
            loading="lazy"
            onError={() => setFailed(src)}
            referrerPolicy="no-referrer"
            src={src}
        />
    );
}

export { SourceIcon };
