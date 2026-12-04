import { GlobalRegistrator } from '@happy-dom/global-registrator';
import { afterAll, afterEach, expect, test } from 'bun:test';

GlobalRegistrator.register({ url: 'http://app.example.com/' });
const { act } = await import('react');
const { AppShell } = await import('./app-shell');
const { reader, renderPage } = await import('../test/inertia');

Object.assign(globalThis, { IS_REACT_ACT_ENVIRONMENT: true });
let unmount = () => {};

afterEach(() => act(() => unmount()));

afterAll(() => GlobalRegistrator.unregister());

async function render(user: typeof reader) {
    const page = await renderPage(
        () => (
            <AppShell>
                <h1>Page not found</h1>
            </AppShell>
        ),
        { url: '/admin', user },
    );
    unmount = page.unmount;
    return page.container;
}

test('an admin sees the Admin only banner on /admin', async () => {
    const container = await render({ ...reader, isAdmin: true });

    expect(container.textContent).toContain('Admin only');
});

test('a reader outside ADMIN_DIDS gets the /admin 404 without the Admin only banner', async () => {
    const container = await render(reader);

    expect(container.textContent).toContain('Page not found');
    expect(container.textContent).not.toContain('Admin only');
});
