import { Form } from '@inertiajs/react';
import { useState, type KeyboardEvent } from 'react';

import { DownloadIcon, KeyboardIcon, SettingsIcon, ShieldIcon, UploadIcon } from '@/components/icons';
import { PersonAvatar } from '@/components/person-avatar';
import { Button } from '@/components/ui/button';
import { MenuButton, MenuLink, MenuList, MenuPopup } from '@/components/ui/menu';
import { Popover, PopoverDescription, PopoverHeader, PopoverTitle, PopoverTrigger } from '@/components/ui/popover';
import { Frame } from '@/design/frame';
import { Text } from '@/design/text';
import { PATHS, SETTINGS_PAGES } from '@/lib/paths';
import { shortcutList } from '@/lib/shortcuts';
import type { AppProfile } from '@/types/inertia';

const settingsIcons = {
    [PATHS.general]: SettingsIcon,
    [PATHS.import]: UploadIcon,
    [PATHS.export]: DownloadIcon,
} as const;

export function AccountMenu({ profile }: { profile: AppProfile }) {
    const accountName = profile.displayName?.trim() || `@${profile.handle}`;
    const [open, setOpen] = useState(false);

    return (
        <Popover open={open} onOpenChange={setOpen}>
            <PopoverTrigger render={<Button variant="ghost" size="avatar" aria-label="Open account menu" />}>
                <PersonAvatar seed={profile.did} src={profile.avatar} />
            </PopoverTrigger>
            <MenuPopup align="end" onKeyDown={moveThroughItems}>
                <PopoverHeader>
                    <PopoverTitle>
                        <Text as="span" display="block" truncate>
                            {accountName}
                        </Text>
                    </PopoverTitle>
                    <PopoverDescription>
                        <Text as="span" display="block" truncate>
                            @{profile.handle}
                        </Text>
                    </PopoverDescription>
                </PopoverHeader>
                <MenuList aria-label="Account">
                    {SETTINGS_PAGES.map(({ label, href, shortcut }) => {
                        const Icon = settingsIcons[href];
                        return (
                            <MenuLink href={href} key={href} keys={shortcut} onClick={() => setOpen(false)}>
                                <Icon size="md" />
                                <Text as="span">{label}</Text>
                            </MenuLink>
                        );
                    })}
                    {profile.isAdmin ? (
                        <MenuLink href={PATHS.admin} onClick={() => setOpen(false)}>
                            <ShieldIcon size="md" />
                            <Text as="span">Admin</Text>
                        </MenuLink>
                    ) : null}
                    <MenuButton
                        hideOnTouch
                        keys="?"
                        onClick={() => {
                            setOpen(false);
                            shortcutList.dispatchEvent(new Event('open'));
                        }}
                    >
                        <KeyboardIcon size="md" />
                        <Text as="span">Keyboard shortcuts</Text>
                    </MenuButton>
                </MenuList>
                <Form action={PATHS.oauthLogout} method="post">
                    <Frame>
                        <Button type="submit" variant="secondary">
                            Log out
                        </Button>
                    </Frame>
                </Form>
            </MenuPopup>
        </Popover>
    );
}

const STEPS: Partial<Record<string, number>> = { ArrowDown: 1, ArrowUp: -1 };

function moveThroughItems(event: KeyboardEvent<HTMLElement>) {
    const step = STEPS[event.key];
    if (!step) return;
    event.preventDefault();
    const items = [...event.currentTarget.querySelectorAll<HTMLElement>('a, button')];
    const index = items.findIndex((item) => item === document.activeElement);
    items.at(index === -1 ? Math.min(step, 0) : (index + step) % items.length)?.focus();
}
