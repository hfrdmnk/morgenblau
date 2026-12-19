import '../css/app.css';

import { createInertiaApp, http, type ResolvedComponent } from '@inertiajs/react';
import { registerSW } from 'virtual:pwa-register';

import { ErrorBoundary } from '@/components/error-boundary';
import { AppRoot } from '@/layouts/app-root';
import { AppShell } from '@/layouts/app-shell';
import { readerTimezone } from '@/lib/digest';

type PageModule = { default: ResolvedComponent };

const pages = import.meta.glob<PageModule>(['./pages/**/*.tsx', '!./pages/**/*.test.tsx', '!./pages/Dev/**'], {
    eager: true,
});
const devPages = import.meta.env.DEV ? import.meta.glob<PageModule>('./pages/Dev/*.tsx') : {};

const PAGES_WITHOUT_SHELL = new Set(['Auth/Login', 'Entries/Show', 'Dev/Styleguide', 'Recommendations/Show']);

registerSW({ immediate: true });
http.onRequest((config) => ({ ...config, headers: { ...config.headers, 'X-Timezone': readerTimezone() } }));

void createInertiaApp({
    resolve: async (name) => {
        const path = `./pages/${name}.tsx`;
        const page = pages[path] ?? (await devPages[path]?.());
        if (!page) throw new Error(`Page not found: ${name}`);
        return page.default;
    },
    layout: (name) => (PAGES_WITHOUT_SHELL.has(name) ? [AppRoot] : [AppRoot, AppShell]),
    strictMode: true,
    withApp: (app) => <ErrorBoundary>{app}</ErrorBoundary>,
    progress: false,
});
