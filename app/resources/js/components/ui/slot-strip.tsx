import type { ComponentProps } from 'react';

import { cn } from 'cn';

const SLOTS = 25;

function SlotStrip({
    icons,
    ...props
}: Omit<ComponentProps<'ul'>, 'className' | 'style' | 'children'> & { icons: (string | null)[] }) {
    return (
        <ul data-slot="slot-strip" className="grid grid-cols-13 gap-1.5 sm:grid-cols-25" {...props}>
            {Array.from({ length: SLOTS }, (_, index) => (
                <li
                    className={cn(
                        'aspect-square overflow-hidden rounded-sm',
                        index < icons.length && !icons[index] ? 'bg-accent' : 'bg-secondary',
                    )}
                    key={index}
                >
                    {icons[index] ? (
                        <img
                            alt=""
                            className="size-full object-cover"
                            loading="lazy"
                            referrerPolicy="no-referrer"
                            src={icons[index]}
                        />
                    ) : null}
                </li>
            ))}
        </ul>
    );
}

export { SlotStrip };
