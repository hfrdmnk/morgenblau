import type { HttpRequestConfig, Page, PageProps } from '@inertiajs/core';
import { App, http, router, type ResolvedComponent } from '@inertiajs/react';
import { act, StrictMode, type ReactNode } from 'react';
import { createRoot } from 'react-dom/client';

import { pageAt } from '@/lib/paths';
import type { AppProfile } from '@/types/inertia';

export const reader: AppProfile = {
    did: 'did:plc:example',
    handle: 'reader.example',
    displayName: null,
    avatar: null,
    isAdmin: false,
    feedbackEnabled: false,
    newsletterAddress: null,
};

type PageOptions = {
    url?: string;
    user?: AppProfile | null;
    props?: PageProps;
    strict?: boolean;
    flash?: Page['flash'];
    answer?: (page: Page, visit: Visit) => Page;
};

const TEST_COMPONENT = 'Test';
let component: ResolvedComponent = () => null;
let shared: { user: AppProfile | null; props: PageProps } = { user: null, props: {} };
let initialized = false;

export const visits: { method: string; url: string; data: unknown }[] = [];

type Visit = (typeof visits)[number];
type Answer = (page: Page, visit: Visit) => Page | Promise<Page>;
let answer: Answer = (page) => page;

export function answerVisits(next: Answer) {
    answer = next;
}

function pageFor(url: string): Page {
    return {
        component:
            (pageAt(new URL(url, window.location.href).pathname) ?? pageAt(window.location.pathname))?.component ??
            TEST_COMPONENT,
        props: { errors: {}, name: 'Morgenblau', auth: { user: shared.user }, ...shared.props },
        sharedProps: ['auth', 'name', 'publicFollowing', 'status'],
        url,
        version: null,
        flash: {},
        rescuedProps: [],
        rememberedState: {},
    };
}

function pathOf(url: string): string {
    const parsed = new URL(url, window.location.href);
    return parsed.pathname + parsed.search;
}

http.setClient({
    async request(config: HttpRequestConfig) {
        const url = pathOf(config.url);
        const visit = { method: config.method, url, data: config.data };
        visits.push(visit);
        return {
            status: 200,
            data: JSON.stringify(await answer(pageFor(url), visit)),
            headers: { 'x-inertia': 'true', 'content-type': 'application/json' },
        };
    },
});

export async function settle() {
    await act(async () => {
        for (let tick = 0; tick < 5; tick++) await new Promise((resolve) => setTimeout(resolve, 0));
    });
}

export async function renderPage(
    ui: (props: PageProps) => ReactNode,
    { url, user = null, props = {}, strict = false, flash = {}, answer: answerWith = (page) => page }: PageOptions = {},
) {
    if (url) window.history.replaceState(null, '', url);
    shared = { user, props };
    component = function TestPage(props: PageProps) {
        return ui(props);
    };
    visits.length = 0;
    answer = answerWith;
    const page = { ...pageFor(pathOf(window.location.href)), flash };
    const container = document.createElement('div');
    document.body.append(container);
    const root = createRoot(container);
    const app = <App initialPage={page} initialComponent={component} resolveComponent={() => component} />;
    if (initialized) {
        const fresh = { ...page, preserveState: true };
        await act(async () => router.replace(fresh));
        await settle();
    }
    await act(async () => root.render(strict ? <StrictMode>{app}</StrictMode> : app));
    initialized = true;
    const unmount = () => {
        act(() => root.unmount());
        container.remove();
    };
    return { container, unmount };
}
