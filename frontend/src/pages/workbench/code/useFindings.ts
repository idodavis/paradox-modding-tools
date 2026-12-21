import { useQuery } from "@pinia/colada";
import * as monaco from "monaco-editor/editor/editor.api";
import { computed, onScopeDispose, watchEffect } from "vue";

import { MAIN_WINDOW_NAME } from "@/app/windows";
import { joinSentence } from "@/lib/format";
import { readQuery } from "@/lib/query";
import { appWindowsQuery, layoutQuery } from "@/queries/app";
import { findingsQuery, fixesQuery } from "@/queries/editor";
import { useModelsStore } from "@/stores/models";
import { useWorkbenchStore } from "@/stores/workbench";
import type { Fix } from "@internal/loadorder";
import type { FileFinding } from "@services/editor";

import { listEditorGroups, TAB_FILE } from "./tabs";

/** The name Monaco knows the findings' markers and the command of their fixes by. */
const FINDINGS_OWNER = "pmt.findings";

/** How Monaco underlines each severity. Critical and Error share its color of an error. */
const MARKER_SEVERITIES: Record<string, monaco.MarkerSeverity> = {
  critical: monaco.MarkerSeverity.Error,
  error: monaco.MarkerSeverity.Error,
  warning: monaco.MarkerSeverity.Warning,
  info: monaco.MarkerSeverity.Info,
};

/**
 * Returns the findings of the files that a tab of any app window shows. From then on the editors
 * of this app window underline each at its first site, where its file is, and their light bulb
 * offers PMT's fix for the ones under the caret.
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
        .filter((tab) => tab.tabType === TAB_FILE)
        .map((tab) => tab.id),
    ),
  ]);
  // The last answer stays while Go is asked again, so that no underline blinks at each key.
  const { data: findingList } = useQuery(() => ({
    ...findingsQuery(openPaths.value),
    placeholderData: (previous) => previous,
  }));

  function listFileFindings(path: string) {
    return (findingList.value?.findings ?? []).filter(
      (finding) => finding.sites?.at(0)?.path === path,
    );
  }

  watchEffect(() => {
    for (const [path, { model }] of modelsStore.openModels) {
      monaco.editor.setModelMarkers(model, FINDINGS_OWNER, listFileFindings(path).map(makeMarker));
    }
  });

  const registered = [
    monaco.editor.registerCommand(FINDINGS_OWNER, (_accessor, fix: Fix, fixedPath: string) => {
      void workbenchStore.applyFix(fix, fixedPath).catch(() => undefined);
    }),
    monaco.languages.registerCodeActionProvider("*", {
      async provideCodeActions(model, _range, { markers }) {
        const path = modelsStore.findPath(model);
        const marked = listFileFindings(path).filter((finding) => {
          const made = makeMarker(finding);

          return markers.some(
            (marker) =>
              marker.message === made.message &&
              marker.startLineNumber === made.startLineNumber &&
              marker.startColumn === made.startColumn,
          );
        });
        // Monaco asks at every move of the caret, and Go is asked only where a finding is.
        const fixes = marked.length === 0 ? [] : ((await readQuery(fixesQuery(marked))) ?? []);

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
  ];

  onScopeDispose(() => registered.forEach((made) => made.dispose()));

  return { findingList };
}

function makeMarker(finding: FileFinding): monaco.editor.IMarkerData {
  return {
    ...(finding.sites?.at(0)?.range ?? new monaco.Range(1, 1, 1, 1)),
    severity: MARKER_SEVERITIES[finding.severity] ?? monaco.MarkerSeverity.Info,
    message: joinSentence(finding.sentence),
  };
}
