import { GlobalRegistrator } from '@happy-dom/global-registrator';
import { afterAll, afterEach, expect, setSystemTime, test } from 'bun:test';

GlobalRegistrator.register({ url: 'http://app.example.com/' });
const { act } = await import('react');
const { router } = await import('@inertiajs/react');
const { AppHeader } = await import('./app-header');
const { Link } = await import('@/components/ui/link');
const { useAppLocation, useNavigationScrollRestoration } = await import('@/hooks/use-app-location');
const { DataSettings } = await import('@/layouts/data-settings');
const { reader, renderPage, settle } = await import('../test/inertia');

Object.assign(globalThis, { IS_REACT_ACT_ENVIRONMENT: true });
let unmount = () => {};

afterEach(() => {
    act(() => unmount());
    setSystemTime();
    Object.defineProperty(window, 'scrollY', { configurable: true, value: 0 });
});

afterAll(() => GlobalRegistrator.unregister());

function Page() {
    const [location] = useAppLocation();
    useNavigationScrollRestoration();
    if (location.startsWith('/settings'))
        return (
            <DataSettings>
                <h1>Settings content</h1>
            </DataSettings>
        );
    if (location === '/admin') return <Link href="/settings/general">Open settings</Link>;
    return (
        <>
            <Link href="/settings/general">Open settings</Link>
            <Link href="/admin">Open admin</Link>
        </>
    );
}

async function render(url: string, user: typeof reader | null = null) {
    const page = await renderPage(
        () => (
            <>
                <AppHeader />
                <Page />
            </>
        ),
        { url, user },
    );
    unmount = () => {
        page.unmount();
        unmount = () => {};
    };
    return page.container;
}

async function follow(anchor: HTMLAnchorElement) {
    await act(async () => anchor.click());
    await settle();
}

function link(container: HTMLElement, name: string): HTMLAnchorElement {
    const found = [...container.querySelectorAll('a')].find(
        (item) => item.getAttribute('aria-label') === name || item.textContent?.trim() === name,
    );
    expect(found).toBeDefined();
    return found!;
}

test('all three modes are direct links, including from settings', async () => {
    const container = await render('/settings/general');
    const nav = container.querySelector('nav[aria-label="Modes"]');
    expect(nav).not.toBeNull();
    expect(nav!.querySelector('[aria-current]')).toBeNull();
    expect(nav!.querySelectorAll('a')).toHaveLength(3);

    await follow(link(container, 'Sources'));
    expect(window.location.pathname).toBe('/sources');
    expect(link(container, 'Sources').getAttribute('aria-current')).toBe('page');
    await follow(link(container, 'Library'));
    expect(window.location.pathname).toBe('/library');
    expect(link(container, 'Library').getAttribute('aria-current')).toBe('page');
    await follow(link(container, 'Digest'));
    expect(window.location.pathname).toBe('/');
});

test('mobile day controls cross a month boundary and cannot go beyond today', async () => {
    setSystemTime(new Date(2026, 2, 1, 12));
    const container = await render('/');
    expect(container.querySelector('button[aria-label="Next day"]')?.hasAttribute('disabled')).toBe(true);
    expect(link(container, 'Previous day').getAttribute('href')).toBe('/?date=2026-02-28');

    await follow(link(container, 'Previous day'));
    expect(window.location.search).toBe('?date=2026-02-28');
    expect(link(container, 'Next day').getAttribute('href')).toBe('/');
    expect(container.querySelector('nav[aria-label="Digest day"]')?.textContent).not.toContain('Today');
    await follow(link(container, 'Next day'));
    expect(window.location.search).toBe('');
    expect(container.querySelector('button[aria-label="Next day"]')?.hasAttribute('disabled')).toBe(true);
});

test('settings tabs retain the original digest date and return scroll position', async () => {
    const container = await render('/?date=2026-09-29');
    Object.defineProperty(window, 'scrollY', { configurable: true, value: 240 });
    await follow(link(container, 'Open settings'));
    await follow(link(container, 'Import'));
    await follow(link(container, 'Export'));
    expect(container.querySelector('nav[aria-label="Settings"] [aria-current]')?.textContent).toBe('Export');
    expect(link(container, 'Back to Digest').getAttribute('href')).toBe('/?date=2026-09-29');
    await follow(link(container, 'Back to Digest'));
    expect(window.location.pathname + window.location.search).toBe('/?date=2026-09-29');
    expect(router.restore<{ scrollY?: number }>('navigation')?.scrollY).toBe(240);
});

test('same-URL navigation cancels pending settings scroll restoration', async () => {
    const originalObserver = globalThis.ResizeObserver;
    const originalScrollTo = window.scrollTo;
    const resizeCallbacks = new Set<() => void>();
    let maxScroll = 500;
    class ContentResizeObserver extends originalObserver {
        resize: () => void;
        constructor(callback: ResizeObserverCallback) {
            super(callback);
            this.resize = () => callback([], this);
        }
        observe() {
            resizeCallbacks.add(this.resize);
        }
        disconnect() {
            resizeCallbacks.delete(this.resize);
        }
    }
    globalThis.ResizeObserver = ContentResizeObserver;
    window.scrollTo = (_options?: number | ScrollToOptions, y?: number) => {
        Object.defineProperty(window, 'scrollY', { configurable: true, value: Math.min(y ?? 0, maxScroll) });
    };
    try {
        const container = await render('/');
        window.scrollTo(0, 240);
        await follow(link(container, 'Open settings'));
        maxScroll = 0;
        await follow(link(container, 'Back to Digest'));
        for (const resize of resizeCallbacks) resize();
        expect(window.scrollY).toBe(0);

        maxScroll = 500;
        for (const resize of resizeCallbacks) resize();
        expect(window.scrollY).toBe(240);

        await follow(link(container, 'Open settings'));
        maxScroll = 0;
        await follow(link(container, 'Back to Digest'));
        await follow(link(container, 'Digest'));
        maxScroll = 500;
        for (const resize of resizeCallbacks) resize();
        expect(window.scrollY).toBe(0);
    } finally {
        act(() => unmount());
        globalThis.ResizeObserver = originalObserver;
        window.scrollTo = originalScrollTo;
    }
});

test('settings return names the previous mode and direct entry falls back to digest', async () => {
    const container = await render('/sources');
    await follow(link(container, 'Open settings'));
    expect(link(container, 'Back to Sources').getAttribute('href')).toBe('/sources');
    expect(link(container, 'Back to Sources').closest('header')).not.toBeNull();
    expect(container.querySelector('[aria-label="Settings"][role="img"]')).toBeNull();
    act(() => unmount());

    const direct = await render('/settings/import');
    expect(link(direct, 'Back to Digest').getAttribute('href')).toBe('/');
});

test('admin, like settings, returns to the mode it was opened from', async () => {
    const container = await render('/sources');
    await follow(link(container, 'Open admin'));
    expect(link(container, 'Back to Sources').getAttribute('href')).toBe('/sources');
    await follow(link(container, 'Open settings'));
    expect(link(container, 'Back to Sources').getAttribute('href')).toBe('/sources');
});

test('the header and mode bar heights reach the page while the header is mounted', async () => {
    const originalObserver = globalThis.ResizeObserver;
    const resizeCallbacks = new Set<() => void>();
    class ManualResizeObserver extends originalObserver {
        resize: () => void;
        constructor(callback: ResizeObserverCallback) {
            super(callback);
            this.resize = () => callback([], this);
        }
        observe() {
            resizeCallbacks.add(this.resize);
        }
        disconnect() {
            resizeCallbacks.delete(this.resize);
        }
    }
    globalThis.ResizeObserver = ManualResizeObserver;
    const root = document.documentElement.style;
    try {
        const container = await render('/');
        const setHeight = (selector: string, height: number) =>
            Object.defineProperty(container.querySelector(selector)!, 'getBoundingClientRect', {
                configurable: true,
                value: () => ({ height }),
            });
        setHeight('header', 132.5);
        setHeight('nav[aria-label="Modes"]', 66);
        for (const resize of resizeCallbacks) resize();
        expect(root.getPropertyValue('--app-header-height')).toBe('132.5px');
        expect(root.getPropertyValue('--app-mode-nav-height')).toBe('66px');

        act(() => unmount());
        expect(root.getPropertyValue('--app-header-height')).toBe('');
        expect(root.getPropertyValue('--app-mode-nav-height')).toBe('');
    } finally {
        globalThis.ResizeObserver = originalObserver;
    }
});

test('the feedback button shows only when the server can send feedback', async () => {
    for (const feedbackEnabled of [true, false]) {
        const container = await render('/', { ...reader, feedbackEnabled });
        expect(container.querySelector('button[aria-label="Send feedback"]') !== null).toBe(feedbackEnabled);
        act(() => unmount());
    }
});
