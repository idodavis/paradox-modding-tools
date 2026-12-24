import { useQuery } from "@pinia/colada";
import * as monaco from "monaco-editor/editor/editor.api";
import { computed, watch } from "vue";

import { disposeOnScope } from "@/app/useMonaco";
import { MAIN_WINDOW_NAME } from "@/app/windows";
import { joinSentence } from "@/lib/format";
import { readQuery } from "@/lib/query";
import { listEditorGroups } from "@/lib/tabs";
import { appWindowsQuery, layoutQuery } from "@/queries/app";
import { findingsQuery, fixesQuery } from "@/queries/editor";
import { useModelsStore } from "@/stores/models";
import { useWorkbenchStore } from "@/stores/workbench";
import type { Fix } from "@internal/loadorder";
import { TabType } from "@services/app";
import type { FileFinding, FindingList } from "@services/editor";

/** The name Monaco knows the findings' markers and the command of their fixes by. */
const FINDINGS_OWNER = "pmt.findings";

/**
 * How Monaco underlines each severity, whose four colors useMonaco sets: its Error is red, its
 * Warning orange, its Info yellow and its Hint blue.
 */
const MARKER_SEVERITIES: Record<string, monaco.MarkerSeverity> = {
  critical: monaco.MarkerSeverity.Error,
  error: monaco.MarkerSeverity.Warning,
  warning: monaco.MarkerSeverity.Info,
  info: monaco.MarkerSeverity.Hint,
};

/**
 * Returns the findings of the files that a tab of any app window shows. From then on the editors
 * of this app window underline each at its first site, where its file is, and their light bulb
 * offers PMT's fix for the ones at the caret.
 */
export function useFindings() {
  const modelsStore = useModelsStore();
  const workbenchStore = useWorkbenchStore();

  const { data: mainWindow } = useQuery(() => layoutQuery(MAIN_WINDOW_NAME));
  const { data: appWindows } = useQuery(appWindowsQuery);
  const openPaths = computed(() => [
    ...new Set(
      [mainWindow.value, ...(appWindows.value ?? [])]
        .flatMap(listEditorGroups)
        .flatMap((editorGroup) => editorGroup.tabs ?? [])
        .filter((tab) => tab.tabType === TabType.TabFile)
        .map((tab) => tab.id),
    ),
  ]);
  // The last answer stays while Go is asked again, so that no underline blinks at each key.
  const { data: findingList } = useQuery(() => ({
    ...findingsQuery(openPaths.value),
    placeholderData: (previous) => previous,
  }));

  // The markers are set by each answer and each model opened alone: between two answers Monaco
  // moves them with the typing, which the last answer's sites would undo.
  watch(
    [findingList, () => [...modelsStore.openModels.keys()].join("\n")],
    () => {
      for (const [path, { model }] of modelsStore.openModels) {
        const findings = listFindingsAt(findingList.value, path, model.getFullModelRange());

        monaco.editor.setModelMarkers(model, FINDINGS_OWNER, findings.map(makeMarker));
      }
    },
    { immediate: true },
  );

  disposeOnScope([
    monaco.editor.registerCommand(FINDINGS_OWNER, (_accessor, fix: Fix, fixedPath: string) => {
      void workbenchStore.applyFix(fix, fixedPath).catch(() => undefined);
    }),
    monaco.languages.registerCodeActionProvider("*", {
      async provideCodeActions(model, range) {
        const path = modelsStore.findPath(model);
        const findings = listFindingsAt(findingList.value, path, range);
        // Monaco asks at every move of the caret, and Go is asked only where a finding is.
        const fixes = findings.length === 0 ? [] : ((await readQuery(fixesQuery(findings))) ?? []);

        return {
          actions: fixes.flatMap((fix) =>
            fix === null
              ? []
              : [
                  {
                    title: fix.label,
                    kind: "quickfix",
                    isPreferred: !fix.isGuess,
                    command: { id: FINDINGS_OWNER, title: fix.label, arguments: [fix, path] },
                  },
                ],
          ),
          dispose: () => undefined,
        };
      },
    }),
  ]);

  return { findingList };
}

/** Returns the findings whose first site is in the file at a path and meets a range of it. */
export function listFindingsAt(
  findingList: FindingList | undefined,
  path: string,
  range: monaco.IRange,
) {
  return (findingList?.findings ?? []).filter((finding) => {
    const site = finding.sites?.at(0);

    return site?.path === path && monaco.Range.areIntersectingOrTouching(site.range, range);
  });
}

function makeMarker(finding: FileFinding): monaco.editor.IMarkerData {
  return {
    ...(finding.sites?.at(0)?.range ?? new monaco.Range(1, 1, 1, 1)),
    severity: MARKER_SEVERITIES[finding.severity] ?? monaco.MarkerSeverity.Hint,
    message: joinSentence(finding.sentence),
  };
}
