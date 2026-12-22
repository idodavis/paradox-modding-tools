import { useQuery } from "@pinia/colada";
import * as monaco from "monaco-editor/editor/editor.api";
import { onScopeDispose, toValue, watch } from "vue";
import type { MaybeRefOrGetter } from "vue";

import { changedLinesQuery } from "@/queries/git";
import type { Hunk } from "@internal/files";

/** The classes of the bar beside lines that were added, changed, and above which lines went. */
// Monaco keeps only the letters, digits and hyphens of a decoration's class.
const ADDED_BAR = "ml-1 border-l-3 border-success";
const CHANGED_BAR = "ml-1 border-l-3 border-info";
const REMOVED_BAR = "ml-1 border-t-3 border-error";

/**
 * Draws beside an editor's lines what its file's text differs by from the last commit's, from now
 * on. A file in no git repository has no bars.
 * @param editor The editor, undefined until it is made.
 * @param path The path of the file it shows, and "" for none.
 */
export function useChangedLines(
  editor: MaybeRefOrGetter<monaco.editor.IStandaloneCodeEditor | undefined>,
  path: MaybeRefOrGetter<string>,
) {
  const { data: hunks } = useQuery(() => ({
    ...changedLinesQuery(toValue(path)),
    enabled: toValue(path) !== "",
  }));
  let bars: monaco.editor.IEditorDecorationsCollection | undefined;

  function markHunk(hunk: Hunk): monaco.editor.IModelDeltaDecoration {
    const addedCount = hunk.added?.length ?? 0;
    const firstLine = Math.max(1, hunk.afterLine);
    const lastLine = firstLine + Math.max(0, addedCount - 1);
    const barClass = hunk.removed?.length ? CHANGED_BAR : ADDED_BAR;

    return {
      range: new monaco.Range(firstLine, 1, lastLine, 1),
      options: { linesDecorationsClassName: addedCount === 0 ? REMOVED_BAR : barClass },
    };
  }

  // The editor drops its bars when it takes another model, so they are drawn after it has.
  watch(
    [() => toValue(editor), hunks],
    ([created, listed]) => {
      bars ??= created?.createDecorationsCollection();
      bars?.set((listed ?? []).map(markHunk));
    },
    { flush: "post" },
  );
  onScopeDispose(() => bars?.clear());
}
