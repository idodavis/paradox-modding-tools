import { askConfirm } from "@/lib/dialog";
import { formatCount } from "@/lib/format";
import { splitPath } from "@/lib/path";
import { didSettle, readQuery } from "@/lib/query";
import { makeCompareTab } from "@/lib/tabs";
import { useOpenTab } from "@/queries/app";
import { unsavedTextsQuery, useResetText, useSaveTexts } from "@/queries/workspace";
import type { Encoding } from "@internal/files";

/** Returns what saves texts, and what asks about unsaved text before it would be lost. */
export function useUnsavedTexts() {
  const { mutateAsync: save } = useSaveTexts();
  const { mutateAsync: resetText } = useResetText();
  const { mutateAsync: openTab } = useOpenTab();

  /**
   * Saves texts by their paths, in an encoding or each in its own, and asks about each whose file
   * another program changed. Returns whether every one was saved: one the user cancelled or
   * compares instead is not.
   */
  async function saveTexts(paths: string[], encoding?: Encoding) {
    const changedPaths = await save({ paths, encoding }).catch(() => undefined);
    if (changedPaths === undefined) {
      return false;
    }

    const overwritten: string[] = [];
    for (const path of changedPaths) {
      const isConfirmed = await askConfirm({
        title: `${splitPath(path).name} changed on disk`,
        description:
          "Another program saved it after you opened it. Saving puts your text in its place.",
        confirmLabel: "Write over it",
        otherLabel: "Compare",
        isDestructive: true,
      });
      if (isConfirmed) {
        overwritten.push(path);
      } else if (isConfirmed === false) {
        await didSettle(
          openTab({
            tab: makeCompareTab({ path, isOnDisk: true }, { path, isOnDisk: false }),
            options: { editorGroup: 0, beside: false, range: null },
          }),
        );
      }
    }

    const isSaved =
      overwritten.length === 0 ||
      (await didSettle(save({ paths: overwritten, encoding, overwritten })));

    return isSaved && overwritten.length === changedPaths.length;
  }

  /**
   * Asks what becomes of files' unsaved text, by their paths, and does it: saved, or let go.
   * Returns whether to go on: a question closed with no answer, or a text that was not saved,
   * stays.
   */
  async function askToSave(paths: string[]) {
    if (paths.length === 0) {
      return true;
    }

    const names = paths.map((path) => splitPath(path).name);
    const isOne = names.length === 1;
    const isSaved = await askConfirm({
      title: isOne
        ? `${names.at(0)} has changes that are not saved.`
        : `${formatCount(names.length, "file")} have changes that are not saved.`,
      description: isOne ? "What you typed is lost if you don't save it." : names.join(", "),
      confirmLabel: "Save",
      otherLabel: "Don't save",
      isOtherDestructive: true,
    });
    if (isSaved === undefined) {
      return false;
    }
    if (isSaved) {
      return saveTexts(paths);
    }

    await Promise.allSettled(paths.map((path) => resetText(path)));

    return true;
  }

  /** Asks about every unsaved text of the open workspace before that is left. */
  async function leaveUnsavedTexts() {
    return askToSave((await readQuery(unsavedTextsQuery)) ?? []);
  }

  return { saveTexts, askToSave, leaveUnsavedTexts };
}
