/**
 * The change bars: the lines of a file changed since its last commit, marked in an editor's gutter and right ruler.
 */
import { useDebounceFn } from "@vueuse/core";
import { Events } from "@wailsio/runtime";
import * as monaco from "monaco-editor/editor/editor.api";

import type { Hunk } from "@services/git/models";
import * as gitApi from "@services/git/service";
import { useGitStore } from "../../../stores/git";
import type { Model } from "./models";

// the gutter class (themes.css) and the ruler color (monaco.ts) of each kind of changed run
const KINDS = {
  added: { className: "pmt-change-added", color: "pmt.changeAdded" },
  changed: { className: "pmt-change-changed", color: "pmt.changeChanged" },
  removed: { className: "pmt-change-removed", color: "pmt.changeRemoved" },
};
// How long the text must rest after an edit, in milliseconds, before the bars refresh.
const WAIT = 400;

/**
 * markChanges draws the change bars of an editor and keeps them current. A file outside every mod's repository has
 * none. It returns a function that stops the refreshing and clears the bars.
 */
export function markChanges(
  codeEditor: monaco.editor.IStandaloneCodeEditor,
  model: Model,
): () => void {
  const bars = codeEditor.createDecorationsCollection();
  let isStopped = false;
  const mark = useDebounceFn(async () => {
    if (isStopped) return;

    const isInRepository = !!useGitStore().findRoot(model.place);
    const hunks = isInRepository
      ? await gitApi.DiffFile(model.place.path, model.model.getValue()).catch(() => [])
      : [];
    if (!isStopped) bars.set((hunks ?? []).map(toDecoration));
  }, WAIT);
  void mark();
  const edits = model.model.onDidChangeContent(() => void mark());
  const stop = Events.On("git:changed", () => void mark());

  return () => {
    isStopped = true;
    edits.dispose();
    stop();
    bars.clear();
  };
}

/** toDecoration returns the gutter bar and ruler mark for one hunk. */
function toDecoration(hunk: Hunk): monaco.editor.IModelDeltaDecoration {
  const kind = KINDS[hunk.kind as keyof typeof KINDS];

  return {
    range: new monaco.Range(hunk.start, 1, hunk.end, 1),
    options: {
      linesDecorationsClassName: kind.className,
      overviewRuler: { color: { id: kind.color }, position: monaco.editor.OverviewRulerLane.Left },
    },
  };
}
