import { useId } from 'react';

import { IconCrossfade } from '@/components/icon-crossfade';
import { CheckIcon, CopyIcon } from '@/components/icons';
import { PdsLink } from '@/components/public-data-hint';
import { Skeleton } from '@/components/ui/skeleton';
import { Button } from '@/components/ui/button';
import { InputGroup, InputGroupButton, InputGroupInput } from '@/components/ui/input-group';
import { VeiledFieldLink } from '@/components/ui/veiled-field';
import { Frame } from '@/design/frame';
import { Text } from '@/design/text';
import { useAppProfile } from '@/hooks/use-app-profile';
import { useCopy } from '@/hooks/use-copy';
import { PATHS } from '@/lib/paths';

type AddressStatus = 'loading' | 'ready' | 'failed';

export function NewsletterAddress({ settings = false, onNavigate }: { settings?: boolean; onNavigate?: () => void }) {
    const heading = useId();
    return (
        <Frame
            as="section"
            aria-labelledby={heading}
            border={settings ? undefined : 'top'}
            gap="l"
            paddingTop={settings ? undefined : '2xl'}
        >
            <Frame gap="2xs">
                <Text as="h2" id={heading} size={settings ? 'lg' : undefined} weight="medium">
                    Newsletters
                </Text>
                <Text size="sm" tone="muted">
                    Subscribe with your private email address.
                </Text>
            </Frame>
            <Frame gap="m">
                <NewsletterAddressField settings={settings} onNavigate={onNavigate} />
                <Text size="xs" tone="subtle" wrap="pretty">
                    Newsletters are private, and Morgenblau never saves them to your <PdsLink />. A newsletter shows up
                    in Sources when its first issue arrives.
                </Text>
            </Frame>
        </Frame>
    );
}

export function NewsletterAddressField({
    settings = false,
    plain = false,
    onNavigate,
}: {
    settings?: boolean;
    plain?: boolean;
    onNavigate?: () => void;
}) {
    const profile = useAppProfile();
    const address = profile?.newsletterAddress ?? '';
    const status: AddressStatus = profile === null ? 'loading' : address ? 'ready' : 'failed';
    if (status !== 'failed')
        return (
            <Skeleton
                data={status === 'ready' ? address : null}
                label="Loading your newsletter address"
                sample="your-address@news.example.com"
            >
                {(value) =>
                    plain ? <PlainNewsletterAddress address={value} /> : <CopyNewsletterAddress address={value} />
                }
            </Skeleton>
        );
    if (settings)
        return (
            <Frame align="start" gap="m">
                <Text role="alert" size="sm" tone="muted">
                    Newsletter delivery isn’t enabled on this server yet.
                </Text>
                <Button variant="secondary" onClick={() => window.location.reload()}>
                    Retry
                </Button>
            </Frame>
        );
    return (
        <VeiledFieldLink
            href={PATHS.general}
            icon={<CopyIcon size="md" />}
            onClick={onNavigate}
            value="your-address@news.example.com"
        >
            View your newsletter settings
        </VeiledFieldLink>
    );
}

const COPY_ADDRESS_FAILURE = {
    title: 'Couldn’t copy the address',
    description: 'Select the address and copy it manually.',
};

function CopyGlyph() {
    return <CopyIcon size="md" />;
}

function CheckGlyph() {
    return <CheckIcon size="md" />;
}

function copyLabel(copied: boolean) {
    return copied ? 'Newsletter address copied' : 'Copy newsletter email address';
}

function PlainNewsletterAddress({ address }: { address: string }) {
    const { copied, copy, instant } = useCopy(address, COPY_ADDRESS_FAILURE);
    const [name, domain] = address.split('@');
    return (
        <Frame align="center" direction="row" gap="2xs" justify="center">
            <Text align="center" break="words" size="sm" tone="muted">
                {name}@<wbr />
                {domain}
            </Text>
            <Button aria-label={copyLabel(copied)} onClick={copy} size="icon-xs" variant="subtle">
                <IconCrossfade
                    icon={copied ? CheckIcon : CopyIcon}
                    instant={instant}
                    name={copied ? 'check' : 'copy'}
                    size="sm"
                />
            </Button>
            <Text as="span" aria-live="polite" visuallyHidden>
                {copied ? 'Newsletter address copied.' : ''}
            </Text>
        </Frame>
    );
}

function CopyNewsletterAddress({ address }: { address: string }) {
    const { copied, copy, instant } = useCopy(address, COPY_ADDRESS_FAILURE);
    return (
        <InputGroup>
            <InputGroupInput
                aria-label="Newsletter email address"
                onFocus={(event) => event.target.select()}
                readOnly
                value={address}
            />
            <InputGroupButton aria-label={copyLabel(copied)} onClick={copy} tone={copied ? 'success' : undefined}>
                <IconCrossfade
                    icon={copied ? CheckGlyph : CopyGlyph}
                    instant={instant}
                    name={copied ? 'check' : 'copy'}
                />
            </InputGroupButton>
            <Text as="span" aria-live="polite" visuallyHidden>
                {copied ? 'Newsletter address copied.' : ''}
            </Text>
        </InputGroup>
    );
}
