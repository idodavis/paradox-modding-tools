import { useQueryCache } from "@pinia/colada";
import { createSharedComposable, useEventListener } from "@vueuse/core";
import * as monaco from "monaco-editor/editor/editor.api";
import EditorWorker from "monaco-editor/editor/editor.worker?worker";
import "monaco-editor/features/register.all";
import "monaco-editor/languages/definitions/javascript/register";
import "monaco-editor/languages/definitions/markdown/register";
import "monaco-editor/languages/definitions/python/register";
import "monaco-editor/languages/definitions/typescript/register";
import "monaco-editor/languages/definitions/yaml/register";
import { jsonDefaults } from "monaco-editor/languages/features/json/register";
import { computed, watchEffect } from "vue";

import { describeTheme } from "@/app/themes";
import { useSettings } from "@/app/useSettings";
import type { Indent } from "@/app/useSettings";
import { readThemeColors } from "@/lib/color";
import { describePath } from "@/lib/origin";
import { splitPath, toFilePath } from "@/lib/path";
import { registerLanguages, TOKEN_COLORS } from "@/lib/syntax";
import { rootsQuery } from "@/queries/workspace";
import { useModelsStore } from "@/stores/models";
import { SettingKey } from "@services/app";

/**
 * Monaco's colors, each as the variable of themes.css it takes and, after a slash, its alpha in
 * two hex digits.
 */
const EDITOR_COLORS: Record<string, string> = {
  "editor.background": "bg-0",
  "editor.foreground": "fg-1",
  "editorGutter.background": "bg-0",
  "editorLineNumber.foreground": "fg-3",
  "editorLineNumber.activeForeground": "fg-1",
  "editorCursor.foreground": "accent",
  "editor.lineHighlightBackground": "bg-3",
  "editor.lineHighlightBorder": "bg-0/00",
  "editor.selectionBackground": "accent/40",
  "editor.inactiveSelectionBackground": "accent/26",
  "editor.selectionHighlightBackground": "accent/1f",
  "editor.wordHighlightBackground": "fg-3/33",
  "editor.findMatchBackground": "accent/66",
  "editor.findMatchHighlightBackground": "accent/33",
  "editorIndentGuide.background1": "line-1",
  "editorIndentGuide.activeBackground1": "line-2",
  "editorWhitespace.foreground": "line-2",
  "editorInlayHint.foreground": "fg-3",
  "editorInlayHint.background": "bg-0/00",
  "editorBracketHighlight.foreground1": "bracket-1",
  "editorBracketHighlight.foreground2": "bracket-2",
  "editorBracketHighlight.foreground3": "bracket-3",
  "editorBracketMatch.background": "accent/26",
  "editorBracketMatch.border": "accent/80",
  "editorError.foreground": "red",
  "editorWarning.foreground": "orange",
  "editorInfo.foreground": "blue",
  "editorLink.activeForeground": "link",
  "editorOverviewRuler.border": "bg-0/00",
  "editorStickyScroll.background": "bg-0",
  "editorStickyScrollHover.background": "bg-3",
  "editorWidget.background": "bg-3",
  "editorWidget.foreground": "fg-1",
  "editorWidget.border": "line-2",
  "input.background": "bg-0",
  "input.border": "line-2",
  "input.foreground": "fg-1",
  "inputOption.activeBorder": "accent",
  "inputOption.activeBackground": "accent/26",
  focusBorder: "accent",
  "list.hoverBackground": "bg-4",
  "list.activeSelectionBackground": "accent/26",
  "list.activeSelectionForeground": "fg-1",
  "list.focusBackground": "accent/26",
  "list.highlightForeground": "accent",
  "scrollbarSlider.background": "line-2/99",
  "scrollbarSlider.hoverBackground": "line-2",
  "scrollbarSlider.activeBackground": "fg-3",
  "minimap.background": "bg-0",
  "peekView.border": "accent",
  "peekViewTitle.background": "bg-2",
  "peekViewTitleLabel.foreground": "fg-1",
  "peekViewTitleDescription.foreground": "fg-3",
  "peekViewResult.background": "bg-1",
  "peekViewResult.fileForeground": "fg-1",
  "peekViewResult.lineForeground": "fg-2",
  "peekViewResult.selectionBackground": "accent/26",
  "peekViewResult.selectionForeground": "fg-1",
  "peekViewResult.matchHighlightBackground": "accent/40",
  "peekViewEditor.background": "bg-0",
  "peekViewEditorGutter.background": "bg-0",
  "peekViewEditor.matchHighlightBackground": "accent/40",
  "diffEditor.insertedLineBackground": "diff-add/33",
  "diffEditor.removedLineBackground": "diff-del/33",
  "diffEditor.insertedTextBackground": "diff-add/33",
  "diffEditor.removedTextBackground": "diff-del/33",
  // Monaco paints no gutter without these two.
  "diffEditorGutter.insertedLineBackground": "diff-add/33",
  "diffEditorGutter.removedLineBackground": "diff-del/33",
  "diffEditorOverview.insertedForeground": "diff-add/cc",
  "diffEditorOverview.removedForeground": "diff-del/cc",
  "diffEditor.border": "line-2",
  "diffEditor.diagonalFill": "line-2",
  "diffEditor.unchangedRegionBackground": "bg-2",
  "diffEditor.unchangedRegionForeground": "fg-2",
  "diffEditor.unchangedCodeBackground": "fg-3/1a",
  "diffEditor.move.border": "blue",
  "diffEditor.moveActive.border": "accent",
};

/**
 * Sets Monaco up, with PMT's own languages and in the app's theme from then on, and returns the
 * options every editor takes from the settings and the block of themes.css that is the theme now.
 * The same to every caller.
 */
export const useMonaco = createSharedComposable(() => {
  const { openWorkspace, readSetting } = useSettings();
  const queryCache = useQueryCache();

  // Names a file or a folder a peek lists by its origin and its relative path.
  function describeUri(uri: monaco.Uri) {
    const path = toFilePath(uri);
    const roots = queryCache.getQueryData(rootsQuery.key) ?? [];
    const described =
      openWorkspace.value == null ? undefined : describePath(openWorkspace.value, roots, path);

    return described === undefined
      ? path
      : [described.name, described.relativePath].filter(Boolean).join(" · ");
  }

  self.MonacoEnvironment = { getWorker: () => new EditorWorker() };
  // Monaco takes its services from the first editor made, so one that shows nothing gives it the
  // app's own, for a peek.
  monaco.editor
    .create(
      document.createElement("div"),
      {},
      {
        textModelService: { createModelReference: referModel },
        labelService: {
          getUriLabel: describeUri,
          getUriBasenameLabel: (uri: monaco.Uri) => splitPath(uri.path).name,
        },
      },
    )
    .dispose();
  // JSON gets its colors alone: Monaco's other JSON features want a worker of their own.
  jsonDefaults.setModeConfiguration({ tokens: true });
  registerLanguages();
  useEventListener(document.fonts, "loadingdone", () => monaco.editor.remeasureFonts());

  const theme = computed(() =>
    describeTheme(
      readSetting(SettingKey.ThemeSetting, "pmt"),
      readSetting(SettingKey.ModeSetting, "dark"),
      openWorkspace.value?.game ?? "",
    ),
  );
  const themeBlock = computed(() => theme.value.block);

  watchEffect(() => {
    const { block, isDark } = theme.value;
    const used = [...Object.values(EDITOR_COLORS), ...Object.values(TOKEN_COLORS)];
    const colors = readThemeColors(block, [...new Set(used.map((color) => color.split("/")[0]))]);

    monaco.editor.defineTheme(block, {
      base: isDark ? "vs-dark" : "vs",
      inherit: true,
      rules: Object.entries(TOKEN_COLORS).map(([token, name]) => ({
        token,
        foreground: colors[name],
        fontStyle: token === "comment" ? "italic" : undefined,
      })),
      colors: Object.fromEntries(
        Object.entries(EDITOR_COLORS).map(([key, color]) => {
          const [name, alpha = ""] = color.split("/");

          return [key, colors[name] + alpha];
        }),
      ),
    });
    monaco.editor.setTheme(block);
  });

  const drawn = computed(() => readSetting<string[]>(SettingKey.DrawnSetting, []));
  const closing = computed(() =>
    readSetting(SettingKey.CloseBracketsSetting, true) ? "languageDefined" : "never",
  );
  const completes = computed(() => readSetting(SettingKey.CompletionSetting, true));
  const indent = computed(() =>
    readSetting<Indent>(SettingKey.IndentSetting, { with: "tabs", size: 4 }),
  );
  const editorOptions = computed<monaco.editor.IEditorOptions & monaco.editor.IGlobalEditorOptions>(
    () => ({
      // Where a file has no indentation of its own, which Monaco finds out.
      tabSize: indent.value.size,
      insertSpaces: indent.value.with === "spaces",
      fontFamily: `"${readSetting(SettingKey.FontSetting, "Geist Mono").replaceAll('"', "")}", "Geist Mono", monospace`,
      fontSize: readSetting(SettingKey.TextSizeSetting, 14),
      lineHeight: readSetting(SettingKey.LineHeightSetting, 1.35),
      padding: { top: 6 },
      lineNumbersMinChars: 4,
      automaticLayout: true,
      // The menu on a word and the hover card are PMT's own.
      contextmenu: false,
      hover: { enabled: "off" },
      fixedOverflowWidgets: true,
      scrollBeyondLastLine: false,
      glyphMargin: false,
      renderLineHighlight: "all",
      // Without this Monaco underlines findings only in files that can be typed in.
      renderValidationDecorations: "on",
      // Go's colors are drawn over the grammar's.
      "semanticHighlighting.enabled": true,
      unicodeHighlight: { ambiguousCharacters: false, invisibleCharacters: false },
      wordWrap: readSetting(SettingKey.WordWrapSetting, false) ? "on" : "off",
      autoClosingBrackets: closing.value,
      autoClosingQuotes: closing.value,
      // The list is Go's alone, with no icons, and a path is typed in quotes.
      quickSuggestions: completes.value ? { other: "on", comments: "off", strings: "on" } : false,
      suggestOnTriggerCharacters: completes.value,
      wordBasedSuggestions: "off",
      suggest: { showIcons: false },
      parameterHints: { enabled: readSetting(SettingKey.SignatureHelpSetting, true) },
      minimap: { enabled: readSetting(SettingKey.MinimapSetting, true) },
      folding: readSetting(SettingKey.FoldingSetting, true),
      guides: { indentation: drawn.value.includes("indentGuides"), bracketPairs: false },
      bracketPairColorization: { enabled: drawn.value.includes("bracketColors") },
      renderWhitespace: drawn.value.includes("whitespace") ? "all" : "selection",
    }),
  );

  return { editorOptions, themeBlock };
});

// Gives Monaco the model of a file that a peek shows, which the models' store opens as it does
// for a tab.
async function referModel(uri: monaco.Uri) {
  // A model that is no file's, as a compare's of the text on disk, is held by what made it.
  const held = uri.scheme === "file" ? null : monaco.editor.getModel(uri);
  if (held !== null) {
    return { object: { textEditorModel: held }, dispose: () => undefined };
  }

  const modelsStore = useModelsStore();
  const sync = modelsStore.openModel(toFilePath(uri));

  await sync.opening;

  const open = modelsStore.openModels.get(sync.path);
  if (open === undefined) {
    const failure = modelsStore.openFailures.get(sync.path);

    void modelsStore.closeModel(sync);
    throw new Error(failure);
  }

  return {
    object: { textEditorModel: open.model },
    dispose: () => void modelsStore.closeModel(sync),
  };
}
