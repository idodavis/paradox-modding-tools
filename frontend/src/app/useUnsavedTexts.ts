import { useOverlay } from "@nuxt/ui/composables";

import ConfirmDialog from "@/components/ConfirmDialog.vue";
import { formatCount } from "@/lib/format";
import { splitPath } from "@/lib/path";
import { readQuery } from "@/lib/query";
import { unsavedTextsQuery, useResetText, useSaveTexts } from "@/queries/workspace";

/** Returns what asks about unsaved text before it would be lost. */
export function useUnsavedTexts() {
  const confirmDialog = useOverlay().create(ConfirmDialog);
  const { mutateAsync: saveTexts } = useSaveTexts();
  const { mutateAsync: resetText } = useResetText();

  /**
   * Asks what becomes of files' unsaved text, by their paths, and does it: saved, or let go.
   * Returns whether to go on: a question closed with no answer, or a text that could not be
   * saved, stays.
   */
  async function askToSave(paths: string[]) {
    if (paths.length === 0) {
      return true;
    }

    const names = paths.map((path) => splitPath(path).name);
    const isSaved: boolean | undefined = await confirmDialog.open({
      title:
        names.length === 1 ? `Save ${names.at(0)}?` : `Save ${formatCount(names.length, "file")}?`,
      description: `${names.join(", ")}: unsaved text is lost where it is not saved.`,
      confirmLabel: "Save",
      cancelLabel: "Don't save",
    });
    if (isSaved === undefined) {
      return false;
    }
    if (isSaved) {
      return saveTexts({ paths }).then(
        () => true,
        () => false,
      );
    }

    await Promise.allSettled(paths.map((path) => resetText(path)));

    return true;
  }

  /** Asks about every unsaved text of the open workspace before that is left. */
  async function leaveUnsavedTexts() {
    return askToSave((await readQuery(unsavedTextsQuery)) ?? []);
  }

  return { askToSave, leaveUnsavedTexts };
}
