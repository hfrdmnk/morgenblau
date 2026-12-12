import { useReducer, useRef } from 'react';
import { toast } from 'sonner';

import { ToastAction } from '@/components/ui/sonner';
import { describeMutationError } from '@/lib/api';
import { deleteSave, saveAgain, saveKey, saveTitle, type LibrarySave } from '@/lib/library';
import { toastMutationError } from '@/lib/mutation-toast';

const REMOVED_TOAST = 'library-removed';

export function useSaveRemoval(refresh: () => void) {
    const removed = useRef(new Set<string>());
    const [, rerender] = useReducer((count: number) => count + 1, 0);

    function remove(save: LibrarySave) {
        const key = saveKey(save);
        removed.current.add(key);
        rerender();
        const done = deleteSave(save);
        done.catch((error: unknown) => {
            removed.current.delete(key);
            rerender();
            toast.dismiss(REMOVED_TOAST);
            toastMutationError(error, 'Couldn’t remove this save. Try again.', () => remove(save));
        });
        toast('Removed from Library', {
            id: REMOVED_TOAST,
            description: saveTitle(save),
            action: (
                <ToastAction
                    id={REMOVED_TOAST}
                    onClick={() =>
                        void done
                            .then(() => saveAgain(save))
                            .then(() => {
                                removed.current.delete(key);
                                refresh();
                            })
                            .catch((error: unknown) =>
                                toast.error(describeMutationError(error, 'Couldn’t put this back in your Library.')),
                            )
                    }
                >
                    Undo
                </ToastAction>
            ),
        });
    }

    return { remove, isRemoved: (save: LibrarySave) => removed.current.has(saveKey(save)) };
}
