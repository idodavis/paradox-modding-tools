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
import { computed, onScopeDispose, watch, watchEffect } from "vue";

import { describeTheme } from "@/app/themes";
import { useOpenedWorkspace } from "@/app/useOpenedWorkspace";
import { makeCodeFontFamily, useSettings } from "@/app/useSettings";
import type { Indent } from "@/app/useSettings";
import { readThemeColors } from "@/lib/color";
import { splitPath, toFilePath } from "@/lib/path";
import { registerLanguages, TOKEN_COLORS } from "@/lib/syntax";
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
  "editor.lineHighlightBackground": "line-current",
  "editor.lineHighlightBorder": "line-current-border",
  "editor.selectionBackground": "accent/40",
  "editor.inactiveSelectionBackground": "accent/26",
  "editor.selectionHighlightBackground": "accent/1f",
  "editor.wordHighlightBackground": "fg-3/33",
  "editor.wordHighlightStrongBackground": "fg-3/33",
  "editor.wordHighlightTextBackground": "fg-3/33",
  "editor.findMatchBackground": "accent/66",
  "editor.findMatchBorder": "accent",
  "editor.findMatchHighlightBackground": "accent/33",
  "editorIndentGuide.background1": "line-1",
  "editorIndentGuide.activeBackground1": "line-2",
  "editorWhitespace.foreground": "line-2",
  "editorInlayHint.foreground": "fg-3",
  "editorInlayHint.background": "bg-0/00",
  // Braces by their depth, in three of the theme's colors of script far apart.
  "editorBracketHighlight.foreground1": "syn-operator",
  "editorBracketHighlight.foreground2": "syn-field",
  "editorBracketHighlight.foreground3": "syn-definition",
  "editorBracketMatch.background": "accent/26",
  "editorBracketMatch.border": "accent/80",
  // Monaco's four severities, each in the color of the one of ours it stands for.
  "editorError.foreground": "severity-critical",
  "editorWarning.foreground": "severity-error",
  "editorInfo.foreground": "severity-warning",
  "editorHint.foreground": "severity-info",
  "editorLink.activeForeground": "link",
  "editorOverviewRuler.border": "bg-0/00",
  "editorOverviewRuler.errorForeground": "severity-critical",
  "editorOverviewRuler.warningForeground": "severity-error",
  "editorOverviewRuler.infoForeground": "severity-warning",
  "editorOverviewRuler.findMatchForeground": "accent/80",
  "editorStickyScroll.background": "bg-0",
  "editorStickyScroll.border": "line-1",
  "editorStickyScroll.shadow": "line-2",
  "editorStickyScrollHover.background": "bg-3",
  "editorMarkerNavigation.background": "bg-2",
  "editorMarkerNavigationError.background": "severity-critical",
  "editorMarkerNavigationWarning.background": "severity-error",
  "editorMarkerNavigationInfo.background": "severity-warning",
  "editorWidget.background": "bg-3",
  "editorWidget.foreground": "fg-1",
  "editorWidget.border": "line-2",
  "editorSuggestWidget.background": "bg-3",
  "editorSuggestWidget.border": "line-2",
  "editorSuggestWidget.foreground": "fg-1",
  "editorSuggestWidget.selectedBackground": "accent/26",
  "editorSuggestWidget.highlightForeground": "accent",
  "editorHoverWidget.background": "bg-3",
  "editorHoverWidget.foreground": "fg-1",
  "editorHoverWidget.border": "line-2",
  // The list of fixes.
  "menu.background": "bg-3",
  "menu.foreground": "fg-1",
  // The parameter the caret is at in the signature help.
  "editorHoverWidget.highlightForeground": "accent",
  // The message that a file takes no typing.
  "inputValidation.infoBackground": "bg-3",
  "inputValidation.infoBorder": "line-2",
  "input.background": "bg-0",
  "input.border": "line-2",
  "input.foreground": "fg-1",
  "inputOption.activeBorder": "accent",
  "inputOption.activeBackground": "accent/26",
  // A field of Monaco's, as the rename box, has a grey frame and selection, as the app's have.
  focusBorder: "line-2",
  "selection.background": "fg-3/4d",
  descriptionForeground: "fg-3",
  "list.hoverBackground": "bg-4",
  "list.activeSelectionBackground": "accent/26",
  "list.activeSelectionForeground": "fg-1",
  "list.focusBackground": "accent/26",
  "list.highlightForeground": "accent",
  "scrollbarSlider.background": "line-2/99",
  "scrollbarSlider.hoverBackground": "line-2",
  "scrollbarSlider.activeBackground": "fg-3",
  "minimap.background": "bg-0",
  "minimap.errorHighlight": "severity-critical",
  "minimap.warningHighlight": "severity-error",
  "minimap.infoHighlight": "severity-warning",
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
  "diffEditor.insertedLineBackground": "green/33",
  "diffEditor.removedLineBackground": "red/33",
  "diffEditor.insertedTextBackground": "green/33",
  "diffEditor.removedTextBackground": "red/33",
  // Monaco paints no gutter without these two.
  "diffEditorGutter.insertedLineBackground": "green/33",
  "diffEditorGutter.removedLineBackground": "red/33",
  "diffEditorOverview.insertedForeground": "green/cc",
  "diffEditorOverview.removedForeground": "red/cc",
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
 * options every editor takes from the settings and the name of Monaco's theme now. The same to
 * every caller.
 */
export const useMonaco = createSharedComposable(() => {
  const { readSetting } = useSettings();
  const { openWorkspace, describePlace } = useOpenedWorkspace();
  const modelsStore = useModelsStore();

  self.MonacoEnvironment = { getWorker: () => new EditorWorker() };
  // Monaco takes its services from the first editor made, so one that shows nothing gives it the
  // app's own, for a peek: the models' store opens a file it shows, and a file or a folder it
  // lists is named by its origin and its relative path.
  monaco.editor
    .create(
      document.createElement("div"),
      {},
      {
        textModelService: { createModelReference: referModel },
        labelService: {
          getUriLabel: (uri: monaco.Uri) => describePlace(toFilePath(uri)),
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
      readSetting<string>(SettingKey.ThemeSetting),
      readSetting<string>(SettingKey.ModeSetting),
      openWorkspace.value?.game ?? "",
    ),
  );
  // Monaco's own name for the theme, which high contrast makes another.
  const monacoTheme = computed(
    () => `${theme.value.block}${theme.value.isHighContrast ? "-contrast" : ""}`,
  );

  watchEffect(() => {
    const { block, isDark, isHighContrast } = theme.value;
    const used = [...Object.values(EDITOR_COLORS), ...Object.values(TOKEN_COLORS)];
    const names = [...new Set(used.map((color) => color.split("/")[0]))];
    const colors = readThemeColors(block, isHighContrast, names);

    monaco.editor.defineTheme(monacoTheme.value, {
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
    monaco.editor.setTheme(monacoTheme.value);
  });
  watch(monacoTheme, () => modelsStore.repaintModels());

  const drawn = computed(() => readSetting<string[]>(SettingKey.DrawnSetting));
  const closing = computed(() =>
    readSetting<boolean>(SettingKey.CloseBracketsSetting) ? "languageDefined" : "never",
  );
  const completes = computed(() => readSetting<boolean>(SettingKey.CompletionSetting));
  const indent = computed(() => readSetting<Indent>(SettingKey.IndentSetting));
  const editorOptions = computed<monaco.editor.IEditorOptions & monaco.editor.IGlobalEditorOptions>(
    () => ({
      // Where a file has no indentation of its own, which Monaco finds out.
      tabSize: indent.value.size,
      insertSpaces: indent.value.with === "spaces",
      fontFamily: makeCodeFontFamily(readSetting<string>(SettingKey.FontSetting)),
      // Monaco sizes in pixels, which the interface's scale does not reach by itself.
      fontSize:
        (readSetting<number>(SettingKey.TextSizeSetting) *
          readSetting<number>(SettingKey.ScaleSetting)) /
        100,
      lineHeight: readSetting<number>(SettingKey.LineHeightSetting),
      padding: { top: 2 },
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
      wordWrap: readSetting<boolean>(SettingKey.WordWrapSetting) ? "on" : "off",
      autoClosingBrackets: closing.value,
      autoClosingQuotes: closing.value,
      // The list is Go's alone, with no icons, and a path is typed in quotes.
      quickSuggestions: completes.value ? { other: "on", comments: "off", strings: "on" } : false,
      suggestOnTriggerCharacters: completes.value,
      wordBasedSuggestions: "off",
      suggest: { showIcons: false },
      parameterHints: { enabled: readSetting<boolean>(SettingKey.SignatureHelpSetting) },
      minimap: { enabled: readSetting<boolean>(SettingKey.MinimapSetting) },
      folding: readSetting<boolean>(SettingKey.FoldingSetting),
      guides: { indentation: drawn.value.includes("indentGuides"), bracketPairs: false },
      bracketPairColorization: { enabled: drawn.value.includes("bracketColors") },
      renderWhitespace: drawn.value.includes("whitespace") ? "all" : "selection",
    }),
  );

  // Gives Monaco the model of a file that a peek shows, which the models' store opens as it does
  // for a tab.
  async function referModel(uri: monaco.Uri) {
    // A model that is no file's, as a compare's of the text on disk, is held by what made it.
    const held = uri.scheme === "file" ? null : monaco.editor.getModel(uri);
    if (held !== null) {
      return { object: { textEditorModel: held }, dispose: () => undefined };
    }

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

  return { editorOptions, monacoTheme };
});

/** Disposes of what was registered with Monaco once the caller's scope ends. */
export function disposeOnScope(registered: monaco.IDisposable[]) {
  onScopeDispose(() => registered.forEach((made) => made.dispose()));
}
