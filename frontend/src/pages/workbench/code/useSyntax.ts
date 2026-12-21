import { useQuery } from "@pinia/colada";
import * as monaco from "monaco-editor/editor/editor.api";
import { computed, onScopeDispose, watch, watchEffect } from "vue";

import { useSettings } from "@/app/useSettings";
import { makeLegend, SCRIPT_LANGUAGE_IDS } from "@/lib/syntax";
import {
  categoriesQuery,
  colorsQuery,
  foldsQuery,
  hintsQuery,
  recoloredQuery,
  tokensQuery,
} from "@/queries/editor";
import { useModelsStore } from "@/stores/models";
import { SettingKey } from "@services/app";

/**
 * Has the editors of this app window show an open file of script as Go reads it, from now on: each
 * word in the color of what it is, a text or a date in words after what stands for it, a fold at
 * each block and a swatch at each color.
 */
export function useSyntax() {
  const modelsStore = useModelsStore();
  const { readSetting } = useSettings();
  const { data: categories } = useQuery(categoriesQuery);
  const legend = computed(() => categories.value && makeLegend(categories.value));

  watchEffect((onCleanup) => {
    const told = legend.value;
    if (told === undefined) {
      return;
    }

    const made = monaco.languages.registerDocumentRangeSemanticTokensProvider(SCRIPT_LANGUAGE_IDS, {
      getLegend: () => told,
      async provideDocumentRangeSemanticTokens(model, { startLineNumber, endLineNumber }) {
        const numbers = await modelsStore.askModel(model, (text) =>
          tokensQuery({ ...text, first: startLineNumber, last: endLineNumber }),
        );

        return numbers ? { data: Uint32Array.from(numbers) } : null;
      },
    });

    onCleanup(() => made.dispose());
  });

  // Monaco asks for the hints again where the setting that hides a key's text changes.
  const hintsChanged = new monaco.Emitter<void>();

  watch(
    () => readSetting(SettingKey.TextHintsSetting, true),
    () => hintsChanged.fire(),
  );

  const registered = [
    hintsChanged,
    monaco.languages.registerInlayHintsProvider(SCRIPT_LANGUAGE_IDS, {
      onDidChangeInlayHints: hintsChanged.event,
      async provideInlayHints(model, { startLineNumber, endLineNumber }) {
        const hints = await modelsStore.askModel(model, (text) =>
          hintsQuery({ ...text, first: startLineNumber, last: endLineNumber }),
        );

        return {
          // An em space sets a hint further from the code than Monaco's own padding does.
          hints: (hints ?? []).map(({ line, column, text }) => ({
            position: { lineNumber: line, column },
            label: `\u{2003}${text}`,
            paddingLeft: true,
          })),
          dispose: () => undefined,
        };
      },
    }),
    monaco.languages.registerFoldingRangeProvider(SCRIPT_LANGUAGE_IDS, {
      async provideFoldingRanges(model) {
        const folds = await modelsStore.askModel(model, foldsQuery);

        // Where Go tells of no block, as in a file it does not read, Monaco folds by indentation.
        return folds?.length
          ? folds.map(({ startLineNumber, endLineNumber }) => ({
              start: startLineNumber,
              end: endLineNumber,
            }))
          : undefined;
      },
    }),
    monaco.languages.registerColorProvider(SCRIPT_LANGUAGE_IDS, {
      async provideDocumentColors(model) {
        const colors = await modelsStore.askModel(model, colorsQuery);

        return (colors ?? []).map(({ range, color }) => ({
          range,
          color: { red: color.r, green: color.g, blue: color.b, alpha: color.a },
        }));
      },
      // The picker writes what Go gives for the color picked, which is typing.
      async provideColorPresentations(model, { range, color }) {
        const picked = { r: color.red, g: color.green, b: color.blue, a: color.alpha };
        const text = await modelsStore.askModel(model, (asked) =>
          recoloredQuery({ ...asked, range, color: picked }),
        );

        return text ? [{ label: text, textEdit: { range, text } }] : [];
      },
    }),
  ];

  onScopeDispose(() => registered.forEach((made) => made.dispose()));
}
