import { InfiniteScroll, router, usePage } from '@inertiajs/react';
import { useEffect, useRef, useState, type ReactNode, type RefObject } from 'react';

import { CopyIcon, ExternalLinkIcon, LoadingIcon, SearchIcon, TrashIcon } from '@/components/icons';
import { ItemList, ListItem } from '@/components/item-list';
import { EmptyState } from '@/components/status-state';
import { Button } from '@/components/ui/button';
import {
    ContextMenu,
    ContextMenuContent,
    ContextMenuItem,
    ContextMenuSeparator,
    ContextMenuTrigger,
} from '@/components/ui/context-menu';
import { Autocomplete, ComboboxContent, ComboboxInput, ComboboxItem, ComboboxList } from '@/components/ui/combobox';
import { Input } from '@/components/ui/input';
import { PostList } from '@/components/ui/post-list';
import { Skeleton } from '@/components/ui/skeleton';
import { Tooltip, TooltipContent, TooltipProvider, TooltipTrigger } from '@/components/ui/tooltip';
import { Frame } from '@/design/frame';
import { Text } from '@/design/text';
import { useAppLocation, useNavigationState, useSearch } from '@/hooks/use-app-location';
import { useCommands } from '@/hooks/use-commands';
import { copyLink } from '@/hooks/use-copy';
import { useDocumentTitle } from '@/hooks/use-document-title';
import { useSaveRemoval } from '@/hooks/use-save-removal';
import { useShortcuts } from '@/hooks/use-shortcuts';
import { ACTIONS, openInTab } from '@/lib/commands';
import {
    completeTag,
    groupSaves,
    LIBRARY_PROPS,
    librarySort,
    libraryView,
    RECENT_SIZE,
    saveKey,
    savedLabel,
    saveSourceLabel,
    saveTitle,
    tagSuggestions,
    type LibraryPage,
    type LibrarySave,
    type LibrarySort,
} from '@/lib/library';
import { libraryHref, saveHref } from '@/lib/paths';

type Removal = ReturnType<typeof useSaveRemoval>;

const HEADINGS = { recent: 'Recent saves', everything: 'Everything in your Library' } as const;

const reloadSaves = () => router.reload({ only: ['saves', ...LIBRARY_PROPS], reset: ['saves'] });

const SEARCH_DELAY = 300;

type Loaded = { saves: LibraryPage; saveCount: number; tags: string[] };

export default function Library({ saves, saveCount, tags }: Partial<Loaded>) {
    const search = useSearch();
    const view = libraryView(search);
    const sort = librarySort(search);
    const query = new URLSearchParams(search).get('q') ?? '';
    const removal = useSaveRemoval(reloadSaves);
    useDocumentTitle('Library');
    return (
        <Frame as="main" id="main" maxWidth="3xl" paddingX={{ base: 'xl', sm: '3xl' }} width="full">
            <Text as="h1" visuallyHidden>
                {HEADINGS[view]}
            </Text>
            <Skeleton
                data={saves && saveCount !== undefined && tags ? { saves, saveCount, tags } : undefined}
                label="Loading your Library"
                sample={SAMPLE}
            >
                {(loaded) => {
                    const shown = loaded.saves.data.filter((save) => !removal.isRemoved(save));
                    const removed = loaded.saves.data.length - shown.length;
                    return view === 'everything' ? (
                        <Everything
                            found={loaded.saves.total - removed}
                            initialQuery={query}
                            removal={removal}
                            saveCount={loaded.saveCount}
                            saves={shown}
                            sort={sort}
                            tags={loaded.tags}
                        />
                    ) : (
                        <Recent removal={removal} saves={shown.slice(0, RECENT_SIZE)} />
                    );
                }}
            </Skeleton>
        </Frame>
    );
}

const SAMPLE_SAVES: LibrarySave[] = [
    'A sample headline that runs about as long as most do',
    'A shorter sample headline',
    'Another sample headline of a typical length',
    'A sample headline',
].map((title, index) => ({
    rkey: `${index}`,
    itemUrl: 'https://example.com/post',
    createdAt: '2026-01-01T00:00:00Z',
    title,
    entrySlug: `${index}`,
    minutes: 4,
    source: { title: 'Example Publication' },
}));

const SAMPLE: Loaded = {
    saves: { data: SAMPLE_SAVES, total: SAMPLE_SAVES.length },
    saveCount: SAMPLE_SAVES.length,
    tags: [],
};

function Recent({ saves, removal }: { saves: LibrarySave[]; removal: Removal }) {
    const [, navigate] = useAppLocation();
    const searchEverything = () => navigate(libraryHref('everything'), { state: { openSearch: true } });
    useShortcuts({ '/': searchEverything, 'Shift+/': searchEverything });
    if (!saves.length) return <EmptyLibrary />;
    return (
        <SaveList removal={removal} saves={saves}>
            <ItemList>
                {saves.map((save) => (
                    <SaveItem
                        detail={savedLabel(save.createdAt)}
                        key={saveKey(save)}
                        from={libraryHref()}
                        removal={removal}
                        save={save}
                    />
                ))}
            </ItemList>
        </SaveList>
    );
}

function Everything({
    saves,
    found,
    saveCount,
    tags,
    sort,
    initialQuery,
    removal,
}: {
    saves: LibrarySave[];
    found: number;
    saveCount: number;
    tags: string[];
    sort: LibrarySort;
    initialQuery: string;
    removal: Removal;
}) {
    const { query, open, focus, input, toggle, change, close, flip } = useLibrarySearch(sort, initialQuery);
    useSortCommand(sort, query);
    if (!saveCount) return <EmptyLibrary />;
    const groups = groupSaves(saves, sort);
    return (
        <Frame gap="4xl">
            <Frame gap="l">
                <Frame align="center" direction="row" gap="l" justify="between" minHeight="control">
                    <Text aria-live="polite" as="span" numeric="tabular" size="sm" tone="subtle">
                        {countLabel(found, saveCount, initialQuery)}
                    </Text>
                    <Frame align="center" direction="row" gap="l">
                        <SortChoices query={query} sort={sort} />
                        <RowAction
                            buttonRef={toggle}
                            keys="/"
                            label="Search your Library"
                            onClick={flip}
                            pressed={open}
                        >
                            <SearchIcon />
                        </RowAction>
                    </Frame>
                </Frame>
                {open ? (
                    <SearchField
                        autoFocus={focus}
                        inputRef={input}
                        onChange={change}
                        onClose={close}
                        query={query}
                        tags={tags}
                    />
                ) : null}
            </Frame>
            {saves.length ? (
                <SaveList removal={removal} saves={groups.flatMap((group) => group.saves)}>
                    <MoreOnScroll>
                        <Frame gap="7xl">
                            {groups.map((group) => (
                                <Frame aria-label={group.title} as="section" gap="2xl" key={group.title}>
                                    <Text as="h2" size="sm" tone="subtle" weight="medium">
                                        {group.title}
                                    </Text>
                                    <ItemList>
                                        {group.saves.map((save) => (
                                            <SaveItem
                                                detail={sort === 'time' ? undefined : savedLabel(save.createdAt)}
                                                from={libraryHref('everything', { sort, query })}
                                                key={saveKey(save)}
                                                removal={removal}
                                                save={save}
                                            />
                                        ))}
                                    </ItemList>
                                </Frame>
                            ))}
                        </Frame>
                    </MoreOnScroll>
                </SaveList>
            ) : (
                <EmptyState
                    action={
                        <Button onClick={close} variant="ghost">
                            Clear search
                        </Button>
                    }
                    description="Search looks in titles, site names and tags."
                    symbol="shelf"
                    title={`Nothing matches “${initialQuery.trim()}”.`}
                />
            )}
        </Frame>
    );
}

function EmptyLibrary() {
    return (
        <EmptyState
            description="Use the bookmark while you read a post, and it shows up here."
            symbol="shelf"
            title="Nothing saved yet."
        />
    );
}

function MoreOnScroll({ children }: { children: ReactNode }) {
    if (!usePage().scrollProps?.saves) return children;
    return (
        <InfiniteScroll buffer={600} data="saves" loading={<MoreLoading />} onlyNext preserveUrl>
            {children}
        </InfiniteScroll>
    );
}

function MoreLoading() {
    return (
        <Frame align="center" paddingY="3xl" role="status">
            <LoadingIcon size="md" spin tone="muted" />
            <Text visuallyHidden>Loading more saves</Text>
        </Frame>
    );
}

function useLibrarySearch(sort: LibrarySort, initialQuery: string) {
    const arrived = useNavigationState()?.openSearch === true;
    const [query, setQuery] = useState(initialQuery);
    const [open, setOpen] = useState(arrived || initialQuery !== '');
    const [focus, setFocus] = useState(arrived);
    const [, navigate] = useAppLocation();
    const input = useRef<HTMLInputElement>(null);
    const toggle = useRef<HTMLButtonElement>(null);
    useEffect(() => {
        if (query === initialQuery) return;
        const timer = setTimeout(
            () => navigate(libraryHref('everything', { sort, query }), { replace: true }),
            SEARCH_DELAY,
        );
        return () => clearTimeout(timer);
    }, [query, initialQuery, sort, navigate]);
    const change = (next: string) => setQuery(next);
    const show = () => {
        setFocus(true);
        setOpen(true);
        input.current?.focus();
    };
    const close = () => {
        change('');
        setOpen(false);
        toggle.current?.focus();
    };
    useShortcuts({ '/': show, 'Shift+/': show });
    return { query, open, focus, input, toggle, change, close, flip: open ? close : show };
}

function SearchField({
    tags: allTags,
    query,
    autoFocus,
    inputRef,
    onChange,
    onClose,
}: {
    tags: string[];
    query: string;
    autoFocus: boolean;
    inputRef: RefObject<HTMLInputElement | null>;
    onChange: (query: string) => void;
    onClose: () => void;
}) {
    const [open, setOpen] = useState(false);
    const tags = tagSuggestions(allTags, query);
    const shown = open && tags.length > 0;
    return (
        <Autocomplete
            autoHighlight
            filter={null}
            items={tags}
            itemToStringValue={(tag: string) => completeTag(query, tag)}
            onOpenChange={setOpen}
            onValueChange={onChange}
            open={shown}
            value={query}
        >
            <ComboboxInput
                aria-label="Search your Library"
                autoFocus={autoFocus}
                enterKeyHint="search"
                onKeyDown={(event) => {
                    if (event.key !== 'Escape' || shown) return;
                    event.preventDefault();
                    event.preventBaseUIHandler();
                    onClose();
                }}
                placeholder="Search titles, sites and #tags"
                ref={inputRef}
                render={<Input />}
                spellCheck={false}
            />
            <ComboboxContent>
                <ComboboxList>
                    {(tag: string) => (
                        <ComboboxItem key={tag} value={tag}>
                            #{tag}
                        </ComboboxItem>
                    )}
                </ComboboxList>
            </ComboboxContent>
        </Autocomplete>
    );
}

function useSortCommand(sort: LibrarySort, query: string) {
    const [, navigate] = useAppLocation();
    useCommands([
        {
            id: 'library:sort',
            group: ACTIONS,
            label: 'Sort by…',
            detail: SORTS.find((choice) => choice.sort === sort)?.label,
            keywords: ['order', 'title', 'site', 'time'],
            step: {
                kind: 'choice',
                title: 'Sort by',
                placeholder: 'Choose an order',
                current: sort,
                options: SORTS.map((choice) => ({ value: choice.sort, label: choice.label })),
                submit: (next) =>
                    navigate(libraryHref('everything', { sort: librarySort(`sort=${next}`), query }), {
                        replace: true,
                    }),
            },
        },
    ]);
}

function countLabel(found: number, total: number, query: string) {
    if (query.trim()) return `${found} of ${total} saves`;
    return total === 1 ? '1 save' : `${total} saves`;
}

const SORTS: Array<{ sort: LibrarySort; label: string }> = [
    { sort: 'title', label: 'Title' },
    { sort: 'site', label: 'Site' },
    { sort: 'time', label: 'Time' },
];

function SortChoices({ sort, query }: { sort: LibrarySort; query: string }) {
    const [, navigate] = useAppLocation();
    const choose = (next: LibrarySort) => navigate(libraryHref('everything', { sort: next, query }), { replace: true });
    return (
        <Frame align="center" aria-label="Sort" direction="row" gap="l" role="group">
            {SORTS.map((choice) => (
                <Button
                    aria-pressed={sort === choice.sort}
                    key={choice.sort}
                    onClick={() => choose(choice.sort)}
                    size="bare"
                    variant="nav"
                >
                    {choice.label}
                </Button>
            ))}
        </Frame>
    );
}

function linkOf(save: LibrarySave): string | null {
    return save.kind === 'newsletter' ? null : (save.targetUrl ?? save.itemUrl);
}

function selectedSave(saves: LibrarySave[]): LibrarySave | undefined {
    const rows = [...document.querySelectorAll('[data-slot=post-list] [data-post]')];
    const row = document.querySelector('[data-slot=post-list] [data-post][data-selected]');
    return row ? saves[rows.indexOf(row)] : undefined;
}

function SaveList({ saves, removal, children }: { saves: LibrarySave[]; removal: Removal; children: ReactNode }) {
    const [target, setTarget] = useState<LibrarySave | null>(null);
    const onSelected = (run: (save: LibrarySave) => void) => () => {
        const save = selectedSave(saves);
        if (save) run(save);
    };
    const remove = onSelected(removal.remove);
    useShortcuts({
        c: onSelected((save) => {
            const link = linkOf(save);
            if (link) copyLink(link);
        }),
        Backspace: remove,
        Delete: remove,
    });
    return (
        <TooltipProvider>
            <ContextMenu>
                <ContextMenuTrigger
                    onContextMenu={(event) => {
                        const rows = [...event.currentTarget.querySelectorAll('[data-post]')];
                        const row = event.target instanceof Element ? event.target.closest('[data-post]') : null;
                        const save = row ? saves[rows.indexOf(row)] : undefined;
                        if (!save) return event.preventBaseUIHandler();
                        setTarget(save);
                    }}
                >
                    <PostList>{children}</PostList>
                </ContextMenuTrigger>
                <ContextMenuContent>
                    {target ? <SaveMenuItems removal={removal} save={target} /> : null}
                </ContextMenuContent>
            </ContextMenu>
        </TooltipProvider>
    );
}

function SaveMenuItems({ save, removal }: { save: LibrarySave; removal: Removal }) {
    const link = linkOf(save);
    return (
        <>
            {link ? (
                <>
                    <ContextMenuItem onClick={() => openInTab(link)}>
                        <ExternalLinkIcon />
                        Open original
                    </ContextMenuItem>
                    <ContextMenuItem onClick={() => copyLink(link)}>
                        <CopyIcon />
                        Copy link
                    </ContextMenuItem>
                    <ContextMenuSeparator />
                </>
            ) : null}
            <ContextMenuItem onClick={() => removal.remove(save)} tone="destructive">
                <TrashIcon />
                Remove from Library
            </ContextMenuItem>
        </>
    );
}

function SaveItem({
    save,
    from,
    detail,
    removal,
}: {
    save: LibrarySave;
    from: string;
    detail?: string;
    removal: Removal;
}) {
    const meta = [saveSourceLabel(save), save.minutes ? `${save.minutes} min` : null, detail]
        .filter(Boolean)
        .join(' · ');
    const link = linkOf(save);
    return (
        <ListItem
            href={saveHref(save, from)}
            icon={save.source?.faviconUrl}
            meta={meta}
            rowActions={
                <>
                    {link ? (
                        <RowAction keys="c" label="Copy link" onClick={() => copyLink(link)}>
                            <CopyIcon />
                        </RowAction>
                    ) : null}
                    <RowAction keys="Backspace" label="Remove from Library" onClick={() => removal.remove(save)}>
                        <TrashIcon />
                    </RowAction>
                </>
            }
            title={saveTitle(save)}
        />
    );
}

function RowAction({
    label,
    keys,
    onClick,
    pressed,
    buttonRef,
    children,
}: {
    label: string;
    keys: string;
    onClick: () => void;
    pressed?: boolean;
    buttonRef?: RefObject<HTMLButtonElement | null>;
    children: ReactNode;
}) {
    return (
        <Tooltip>
            <TooltipTrigger
                render={
                    <Button
                        aria-label={label}
                        aria-pressed={pressed}
                        onClick={onClick}
                        ref={buttonRef}
                        size="icon-sm"
                        variant="quiet"
                    >
                        {children}
                    </Button>
                }
            />
            <TooltipContent keys={keys}>{label}</TooltipContent>
        </Tooltip>
    );
}
