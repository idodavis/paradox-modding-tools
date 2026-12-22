import { useQuery } from "@pinia/colada";
import * as monaco from "monaco-editor/editor/editor.api";
import { computed, onScopeDispose, watch } from "vue";

import { disposeOnScope } from "@/app/useMonaco";
import { makeCompareTab } from "@/lib/tabs";
import { gitStatusQuery } from "@/queries/git";
import { useModelsStore } from "@/stores/models";
import { useWorkbenchStore } from "@/stores/workbench";

/** A merge conflict in a text, by the lines of git's three markers. */
interface MergeConflict {
  startLine: number;
  middleLine: number;
  endLine: number;
}

/** A side of a merge conflict: what the branch checked out has, or what comes in. */
type ConflictSide = "current" | "incoming";

/** A lens above a merge conflict that leaves the sides it keeps in place of the conflict. */
interface AcceptLens {
  title: string;
  kept: ConflictSide[];
}

const ACCEPT_LENSES: AcceptLens[] = [
  { title: "Accept current", kept: ["current"] },
  { title: "Accept incoming", kept: ["incoming"] },
  { title: "Accept both", kept: ["current", "incoming"] },
];

const ACCEPT_COMMAND = "pmt.mergeConflict.accept";
const COMPARE_COMMAND = "pmt.mergeConflict.compare";

/** git's markers, each at the start of its line. */
const MARKERS = "^(<<<<<<<|=======|>>>>>>>)";

/** The classes of the decoration behind each side's lines, its marker's line among them. */
const SIDE_DECORATIONS: Record<ConflictSide, string> = {
  current: "bg-success opacity-15",
  incoming: "bg-info opacity-15",
};

/** A model of a file git reports unmerged, as it is followed. */
interface FollowedModel {
  decorations: string[];
  listener: monaco.IDisposable;
}

/**
 * Has the editors of this app window show the merge conflicts in the files git reports unmerged,
 * from now on: a decoration behind each side, and above them the lenses that accept a side or
 * both, or compare the two files.
 */
export function useMergeConflicts() {
  const modelsStore = useModelsStore();
  const workbenchStore = useWorkbenchStore();

  const { data: gitStatus } = useQuery(gitStatusQuery);
  const unmergedPaths = computed(
    () =>
      new Set(
        (gitStatus.value?.repositories ?? [])
          .flatMap((repository) => repository.changedFiles ?? [])
          .filter((changed) => changed.hasMergeConflict)
          .map((changed) => changed.path),
      ),
  );

  function listConflicts(model: monaco.editor.ITextModel) {
    const conflicts: MergeConflict[] = [];
    let startLine = 0;
    let middleLine = 0;

    for (const { range } of model.findMatches(MARKERS, false, true, true, null, false)) {
      const line = range.startLineNumber;
      const marker = model.getValueInRange(range);

      if (marker.startsWith("<")) {
        [startLine, middleLine] = [line, 0];
      } else if (marker.startsWith("=") && startLine > 0) {
        middleLine = line;
      } else if (marker.startsWith(">") && middleLine > 0) {
        conflicts.push({ startLine, middleLine, endLine: line });
        [startLine, middleLine] = [0, 0];
      }
    }

    return conflicts;
  }

  // A decoration is the model's own, so that every editor of the text shows it.
  const followedModels = new Map<monaco.editor.ITextModel, FollowedModel>();

  function drawDecorations(model: monaco.editor.ITextModel) {
    const followed = followedModels.get(model);
    const drawn = listConflicts(model).flatMap(({ startLine, middleLine, endLine }) => [
      {
        range: new monaco.Range(startLine, 1, middleLine - 1, 1),
        options: { isWholeLine: true, className: SIDE_DECORATIONS.current },
      },
      {
        range: new monaco.Range(middleLine + 1, 1, endLine, 1),
        options: { isWholeLine: true, className: SIDE_DECORATIONS.incoming },
      },
    ]);

    if (followed) {
      followed.decorations = model.deltaDecorations(followed.decorations, drawn);
    }
  }

  function leaveModel(model: monaco.editor.ITextModel) {
    const followed = followedModels.get(model);

    followed?.listener.dispose();
    if (followed && !model.isDisposed()) {
      model.deltaDecorations(followed.decorations, []);
    }
    followedModels.delete(model);
  }

  watch(
    [unmergedPaths, () => [...modelsStore.openModels.keys()].join("\n")],
    () => {
      const unmerged = [...modelsStore.openModels]
        .filter(([path]) => unmergedPaths.value.has(path))
        .map(([, { model }]) => model);

      [...followedModels.keys()].filter((model) => !unmerged.includes(model)).forEach(leaveModel);
      for (const model of unmerged.filter((other) => !followedModels.has(other))) {
        const listener = model.onDidChangeContent(() => drawDecorations(model));

        followedModels.set(model, { decorations: [], listener });
        drawDecorations(model);
      }
    },
    { immediate: true },
  );
  onScopeDispose(() => [...followedModels.keys()].forEach(leaveModel));

  // The lines a side keeps, with their line endings, stand in place of the whole conflict.
  function accept(uri: monaco.Uri, conflict: MergeConflict, kept: ConflictSide[]) {
    const model = monaco.editor.getModel(uri);
    const { startLine, middleLine, endLine } = conflict;
    const sides: Record<ConflictSide, monaco.Range> = {
      current: new monaco.Range(startLine + 1, 1, middleLine, 1),
      incoming: new monaco.Range(middleLine + 1, 1, endLine, 1),
    };

    model?.pushEditOperations(
      [],
      [
        {
          range: model.validateRange(new monaco.Range(startLine, 1, endLine + 1, 1)),
          text: kept.map((side) => model.getValueInRange(sides[side])).join(""),
        },
      ],
      () => null,
    );
  }

  disposeOnScope([
    monaco.editor.registerCommand(
      ACCEPT_COMMAND,
      (_accessor, uri: monaco.Uri, conflict: MergeConflict, kept: ConflictSide[]) =>
        accept(uri, conflict, kept),
    ),
    monaco.editor.registerCommand(COMPARE_COMMAND, (_accessor, path: string) => {
      void workbenchStore.openTab(
        makeCompareTab({ path, revision: "HEAD" }, { path, revision: "MERGE_HEAD" }),
      );
    }),
    monaco.languages.registerCodeLensProvider("*", {
      provideCodeLenses(model) {
        const path = modelsStore.findPath(model);
        const conflicts = unmergedPaths.value.has(path) ? listConflicts(model) : [];
        const lenses = conflicts.flatMap((conflict) => {
          const range = new monaco.Range(conflict.startLine, 1, conflict.startLine, 1);

          return [
            ...ACCEPT_LENSES.map(({ title, kept }) => ({
              range,
              command: { id: ACCEPT_COMMAND, title, arguments: [model.uri, conflict, kept] },
            })),
            { range, command: { id: COMPARE_COMMAND, title: "Compare", arguments: [path] } },
          ];
        });

        return { lenses, dispose: () => undefined };
      },
    }),
  ]);
}
