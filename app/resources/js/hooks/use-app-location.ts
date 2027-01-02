import type { Page, VisitCallbacks, VisitOptions } from '@inertiajs/core';
import { router, usePage } from '@inertiajs/react';
import { useEffect } from 'react';

import { isAccountMenuPath, pageAt } from '@/lib/paths';

export type AppNavigationState = {
    settingsReturn?: { href: string; scrollY: number };
    scrollY?: number;
    openSearch?: boolean;
    followed?: { from: string; title: string | null; to: string };
};

type NavigateOptions = { replace?: boolean; state?: AppNavigationState };

const STATE_KEY = 'navigation';
let pending: { href: string; state: AppNavigationState } | null = null;

function pathOf(href: string): string {
    const url = new URL(href, window.location.href);
    return url.pathname + url.search;
}

function rememberedState(): AppNavigationState | null {
    return (router.restore(STATE_KEY) as AppNavigationState | undefined) ?? null;
}

export function navigationCallbacks(
    href: string,
    state: AppNavigationState = {},
): Pick<VisitCallbacks, 'onBefore' | 'onSuccess' | 'onFinish'> {
    return {
        onBefore: () => {
            let next = state;
            if (isAccountMenuPath(new URL(href, window.location.href).pathname)) {
                next = {
                    ...state,
                    settingsReturn: isAccountMenuPath(window.location.pathname)
                        ? rememberedState()?.settingsReturn
                        : { href: window.location.pathname + window.location.search, scrollY: window.scrollY },
                };
            }
            pending = { href: pathOf(href), state: next };
        },
        onSuccess: () => {
            if (pending) router.remember(pending.state, STATE_KEY);
        },
        onFinish: ({ interrupted }) => {
            if (!interrupted) pending = null;
        },
    };
}

export function pageVisit(
    href: string,
    component: string,
): Pick<VisitOptions, 'preserveState' | 'component' | 'pageProps'> {
    const next = pageAt(new URL(href, window.location.href).pathname);
    if (!next || next.component === component) return { preserveState: (page: Page) => page.component === component };
    return { component: next.component, pageProps: (_, shared) => ({ ...shared, ...next.params }) };
}

export function useAppLocation() {
    const { component, url } = usePage();
    const location = new URL(url, window.location.href).pathname;
    const navigate = (to: string, options: NavigateOptions = {}) =>
        router.visit(to, {
            replace: options.replace,
            ...pageVisit(to, component),
            preserveScroll: Boolean(options.state?.scrollY),
            ...navigationCallbacks(to, options.state),
        });
    return [location, navigate] as const;
}

export function useSearch(): string {
    const { url } = usePage();
    return new URL(url, window.location.href).search.slice(1);
}

export function useNavigationState(): AppNavigationState | null {
    const { url } = usePage();
    if (pending && pending.href === pathOf(url)) return pending.state;
    return rememberedState();
}

export function useNavigationScrollRestoration() {
    const state = useNavigationState();

    useEffect(() => {
        const target = state?.scrollY;
        if (!target) return;

        const observer = new ResizeObserver(() => {
            window.scrollTo(0, target);
            if (Math.abs(window.scrollY - target) < 1) observer.disconnect();
        });
        observer.observe(document.body);
        const cancel = () => observer.disconnect();
        window.addEventListener('wheel', cancel, { passive: true });
        window.addEventListener('touchstart', cancel, { passive: true });
        window.addEventListener('keydown', cancel);
        return () => {
            observer.disconnect();
            window.removeEventListener('wheel', cancel);
            window.removeEventListener('touchstart', cancel);
            window.removeEventListener('keydown', cancel);
        };
    }, [state]);
}
