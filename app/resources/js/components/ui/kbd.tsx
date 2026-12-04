import type { ComponentProps } from 'react';

function Kbd({
    hideOnTouch = false,
    ...props
}: Omit<ComponentProps<'kbd'>, 'className' | 'style'> & { hideOnTouch?: boolean }) {
    return (
        <kbd
            className={`rounded-sm px-1.5 font-sans text-xs text-subtle-foreground shadow-hairline${hideOnTouch ? ' hidden pointer-fine:inline' : ''}`}
            {...props}
        />
    );
}

const APPLE = typeof navigator !== 'undefined' && /Mac|iPhone|iPad/.test(navigator.userAgent);
const KEY_NAMES: Record<string, string> = {
    Mod: APPLE ? '⌘' : 'Ctrl',
    Shift: '⇧',
    ArrowLeft: '←',
    ArrowRight: '→',
    ArrowUp: '↑',
    ArrowDown: '↓',
    Enter: '↵',
    Escape: 'Esc',
    Backspace: '⌫',
    Delete: 'Del',
};

function Keys({ keys }: { keys: string }) {
    return (
        <span className="inline-flex shrink-0 gap-0.5">
            {keys.split(' ').map((combo) => (
                <Kbd key={combo}>
                    {combo
                        .split('+')
                        .map((key) => KEY_NAMES[key] ?? key.toUpperCase())
                        .join(APPLE ? '' : ' ')}
                </Kbd>
            ))}
        </span>
    );
}

export { Kbd, Keys };
