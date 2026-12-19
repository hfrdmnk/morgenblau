import { useState, type ComponentProps } from 'react';

const SLOTS = 25;

type Slot = { icon: string | null; initial: string };

function SlotStrip({
    slots,
    ...props
}: Omit<ComponentProps<'ul'>, 'className' | 'style' | 'children'> & { slots: Slot[] }) {
    return (
        <ul data-slot="slot-strip" className="grid grid-cols-13 gap-1.5 sm:grid-cols-25" {...props}>
            {Array.from({ length: SLOTS }, (_, index) => (
                <li className="aspect-square overflow-hidden rounded-sm bg-secondary" key={index}>
                    {slots[index] ? <SlotFace {...slots[index]} /> : null}
                </li>
            ))}
        </ul>
    );
}

function SlotFace({ icon, initial }: Slot) {
    const [failed, setFailed] = useState<string | null>(null);
    if (icon && failed !== icon) {
        return (
            <img
                alt=""
                className="size-full object-cover"
                loading="lazy"
                onError={() => setFailed(icon)}
                referrerPolicy="no-referrer"
                src={icon}
            />
        );
    }
    return (
        <span className="flex size-full items-center justify-center bg-atmosphere-blue text-xs font-medium text-atmosphere-blue-foreground">
            {initial}
        </span>
    );
}

export { SlotStrip };
