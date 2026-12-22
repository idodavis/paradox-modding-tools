import * as monaco from "monaco-editor/editor/editor.api";

import { disposeOnScope } from "@/app/useMonaco";
import { toFilePath } from "@/lib/path";
import { readQuery } from "@/lib/query";
import { SCRIPT_LANGUAGE_IDS } from "@/lib/syntax";
import { makeFileTab } from "@/lib/tabs";
import { caretQuery, referencesQuery, useRenameDefinition } from "@/queries/editor";
import { useModelsStore } from "@/stores/models";
import { useWorkbenchStore } from "@/stores/workbench";
import type { Site } from "@internal/document";

/**
 * Has the editors of this app window go to the sites of the word at the caret, from now on: where
 * the definition it names is defined, the copy the game uses first, and where it is referred to,
 * and rename it at all of them. A site in another file opens in a tab.
 */
export function useSites() {
  const modelsStore = useModelsStore();
  const workbenchStore = useWorkbenchStore();
  const { mutateAsync: renameDefinition } = useRenameDefinition();

  disposeOnScope([
    monaco.languages.registerDefinitionProvider(SCRIPT_LANGUAGE_IDS, {
      async provideDefinition(model, position) {
        const caret = await modelsStore.askAt(model, position, caretQuery);
        const image = caret?.hoverCard?.image;
        if (image) {
          return [toLocation({ path: image, range: new monaco.Range(1, 1, 1, 1) })];
        }

        return (caret?.definition?.copies ?? []).map((copy) => toLocation(copy.site));
      },
    }),
    monaco.languages.registerReferenceProvider(SCRIPT_LANGUAGE_IDS, {
      async provideReferences(model, position) {
        const definition = (await modelsStore.askAt(model, position, caretQuery))?.definition;
        const references =
          definition &&
          (await readQuery(
            referencesQuery({
              database: definition.database,
              definitionKey: definition.key,
              askedFrom: modelsStore.findPath(model),
            }),
          ));

        return (references ?? []).map((reference) => toLocation(reference.site));
      },
    }),
    monaco.languages.registerRenameProvider(SCRIPT_LANGUAGE_IDS, {
      async resolveRenameLocation(model, position) {
        const caret = await modelsStore.askAt(model, position, caretQuery);

        return caret?.canRename && caret.definition
          ? { range: caret.range, text: caret.definition.key }
          : {
              range: monaco.Range.fromPositions(position),
              text: "",
              rejectReason: "Nothing here can be renamed.",
            };
      },
      // Go writes the new key in every file, and the models read their texts again: Monaco is
      // given no edit to make. A refusal is said by the mutation.
      async provideRenameEdits(model, position, newKey) {
        const definition = (await modelsStore.askAt(model, position, caretQuery))?.definition;
        if (definition) {
          await renameDefinition({
            database: definition.database,
            definitionKey: definition.key,
            askedFrom: modelsStore.findPath(model),
            newKey,
          }).catch(() => undefined);
        }

        return { edits: [] };
      },
    }),
    // An editor shows one file, so a site of another opens in a tab.
    monaco.editor.registerEditorOpener({
      openCodeEditor(_source, resource, shown) {
        const range = monaco.Position.isIPosition(shown)
          ? monaco.Range.fromPositions(shown)
          : (shown ?? null);

        void workbenchStore.openTab(makeFileTab(toFilePath(resource), true), { range });

        return true;
      },
    }),
  ]);
}

function toLocation(site: Site): monaco.languages.Location {
  return { uri: monaco.Uri.file(site.path), range: site.range };
}
