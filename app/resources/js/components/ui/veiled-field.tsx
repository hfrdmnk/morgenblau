import type { ReactNode } from 'react';
import { RouterLink } from '@/components/ui/link';

const field = 'relative block h-10 overflow-hidden rounded-md bg-input text-sm';

function Veil({ value, icon, children }: { value: string; icon?: ReactNode; children: ReactNode }) {
    return (
        <>
            <span
                aria-hidden="true"
                className="flex h-full items-center justify-between gap-2 px-3 text-subtle-foreground blur-veil select-none"
            >
                <span className="truncate">{value}</span>
                {icon}
            </span>
            <span className="absolute inset-0 flex items-center justify-center gap-2 bg-input-soft px-3 text-center font-medium">
                {children}
            </span>
        </>
    );
}

function VeiledFieldLink({
    href,
    onClick,
    value,
    icon,
    children,
}: {
    href: string;
    onClick?: () => void;
    value: string;
    icon?: ReactNode;
    children: ReactNode;
}) {
    return (
        <RouterLink className={field} data-slot="veiled-field" href={href} onClick={onClick}>
            <Veil icon={icon} value={value}>
                {children}
            </Veil>
        </RouterLink>
    );
}

function VeiledField({ value, icon, children }: { value: string; icon?: ReactNode; children: ReactNode }) {
    return (
        <div className={field} data-slot="veiled-field">
            <Veil icon={icon} value={value}>
                {children}
            </Veil>
        </div>
    );
}

export { VeiledField, VeiledFieldLink };
