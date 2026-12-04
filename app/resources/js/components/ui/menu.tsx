import type { ComponentProps, ReactNode } from 'react';

import { Keys } from '@/components/ui/kbd';
import { PopoverContent } from '@/components/ui/popover';
import { RouterLink } from '@/components/ui/link';

const ITEM = 'flex min-h-10 w-full items-center gap-3 rounded-md px-2 text-sm hover:bg-secondary';

function MenuPopup(props: Omit<ComponentProps<typeof PopoverContent>, 'className' | 'style'>) {
    return <PopoverContent className="w-64" {...props} />;
}

function MenuList(props: Omit<ComponentProps<'nav'>, 'className' | 'style'>) {
    return <nav className="-mx-2 select-none" {...props} />;
}

function ItemKeys({ keys, children }: { keys?: string; children: ReactNode }) {
    return (
        <>
            {children}
            {keys ? (
                <span className="ml-auto hidden pointer-fine:inline-flex">
                    <Keys keys={keys} />
                </span>
            ) : null}
        </>
    );
}

function MenuLink({
    keys,
    children,
    ...props
}: Omit<ComponentProps<'a'>, 'className' | 'style'> & { href: string; keys?: string }) {
    return (
        <RouterLink aria-keyshortcuts={keys} className={ITEM} {...props}>
            <ItemKeys keys={keys}>{children}</ItemKeys>
        </RouterLink>
    );
}

function MenuButton({
    hideOnTouch = false,
    keys,
    children,
    ...props
}: Omit<ComponentProps<'button'>, 'className' | 'style'> & { hideOnTouch?: boolean; keys?: string }) {
    return (
        <button
            aria-keyshortcuts={keys}
            className={`${ITEM} cursor-pointer${hideOnTouch ? ' hidden pointer-fine:flex' : ''}`}
            type="button"
            {...props}
        >
            <ItemKeys keys={keys}>{children}</ItemKeys>
        </button>
    );
}

export { MenuButton, MenuLink, MenuList, MenuPopup };
