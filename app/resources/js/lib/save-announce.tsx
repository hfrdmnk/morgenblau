import { toast } from 'sonner';

import { SaveToast } from '@/components/save-toast';
import { ToastAction } from '@/components/ui/sonner';
import type { EntrySave } from '@/lib/entry-save';

const SAVE_TOAST = 'entry-save';
const REMOVED_TOAST = 'entry-save-removed';

export function announceSave(save: EntrySave) {
    toast.dismiss(REMOVED_TOAST);
    const show = (duration: number) =>
        toast.custom(() => <SaveToast onHold={(held) => show(held ? Infinity : 3000)} save={save} />, {
            id: SAVE_TOAST,
            duration,
        });
    show(5000);
}

export function announceRemove(save: EntrySave, tags: string[]) {
    const removed = save.remove();
    void removed.then((done) => {
        if (!done) toast.dismiss(REMOVED_TOAST);
    });
    toast.dismiss(SAVE_TOAST);
    toast('Removed from Library', {
        id: REMOVED_TOAST,
        action: (
            <ToastAction id={REMOVED_TOAST} onClick={() => void (tags.length ? save.setTags(tags) : save.save())}>
                Undo
            </ToastAction>
        ),
    });
    return removed;
}

export function dismissSaveToasts() {
    toast.dismiss(SAVE_TOAST);
    toast.dismiss(REMOVED_TOAST);
}
