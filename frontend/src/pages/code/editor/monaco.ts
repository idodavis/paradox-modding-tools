/** Monaco's setup, done once: the Paradox languages, their providers, the themes and the editor options. */
import { useEventBus } from "@vueuse/core";
import Color from "colorjs.io";
import * as monaco from "monaco-editor/editor/editor.api";
import "monaco-editor/features/register.all";
import "monaco-editor/editor/contrib/semanticTokens/browser/viewportSemanticTokens";
import "monaco-editor/languages/definitions/javascript/register";
import "monaco-editor/languages/definitions/markdown/register";
import "monaco-editor/languages/definitions/python/register";
import "monaco-editor/languages/definitions/typescript/register";
import { jsonDefaults } from "monaco-editor/languages/features/json/register";
import EditorWorker from "monaco-editor/editor/editor.worker?worker";
import { watch } from "vue";

import type { editor, languages } from "monaco-editor";

import { step } from "@/app/commands";
import { loadQuery } from "@/lib/query";
import { SYNTAX } from "@/lib/syntax";
import { legendQuery } from "@/queries/editor";
import { placeQuery } from "@/queries/workspace";
import { useAgentStore } from "@/stores/agent";
import { useSettingsStore } from "@/stores/settings";
import { useUndoStore, type Direction } from "@/stores/undo";
import { COMMAND_BUS } from "@/stores/windows";

import { registerConflicts } from "./conflicts";
import { DESCRIPTOR, LOCALIZATION, SCRIPT } from "./grammars";
import { findByText, openModel, repaintModels, setupModels } from "./models";
import { labelService, registerProviders } from "./providers";

/** LANGUAGES lists each Paradox language with its label, grammar and word pattern. */
const LANGUAGES = [
  { id: "paradox-script", label: "Paradox Script", grammar: SCRIPT, word: /[\w.:@$-]+/ },
  { id: "paradox-gui", label: "Paradox GUI", grammar: SCRIPT, word: /[\w.:@$-]+/ },
  {
    id: "paradox-localization",
    label: "Paradox localization",
    grammar: LOCALIZATION,
    word: /[\w$.-]+/,
  },
  // a game's readme/info is prose around script examples: the script's colors, and Go's answers where an example
  // names something, though Go reports no problem in it
  { id: "paradox-readme", label: "Game readme/info", grammar: SCRIPT, word: /[\w.:@$-]+/ },
  // a .mod descriptor is written as script; metadata.json is Monaco's own JSON
  { id: "paradox-descriptor", label: "Mod descriptor", grammar: DESCRIPTOR, word: /[\w.:@$-]+/ },
];
const PAIRS = [
  { open: "{", close: "}" },
  { open: "[", close: "]" },
  { open: "(", close: ")" },
  { open: '"', close: '"', notIn: ["string", "comment"] },
];
const CONFIGURATION: languages.LanguageConfiguration = {
  comments: { lineComment: "#" },
  brackets: [
    ["{", "}"],
    ["[", "]"],
    ["(", ")"],
  ],
  autoClosingPairs: PAIRS,
  surroundingPairs: PAIRS,
  colorizedBracketPairs: [
    ["{", "}"],
    ["[", "]"],
  ],
};

/** The keys that go over a step, with the direction each gives the command. */
const STEP_KEYS: { keybinding: number; commandArgs: Direction }[] = [
  { keybinding: monaco.KeyMod.CtrlCmd | monaco.KeyCode.KeyZ, commandArgs: "undo" },
  { keybinding: monaco.KeyMod.CtrlCmd | monaco.KeyCode.KeyY, commandArgs: "redo" },
  {
    keybinding: monaco.KeyMod.CtrlCmd | monaco.KeyMod.Shift | monaco.KeyCode.KeyZ,
    commandArgs: "redo",
  },
];

const defined = new Set<string>();

/** setupMonaco sets Monaco up once, before the first editor is created. */
export function setupMonaco(): void {
  self.MonacoEnvironment = { getWorker: () => new EditorWorker() };
  // Monaco takes its services from the first editor created, so a throwaway editor passes in the app's own.
  monaco.editor
    .create(
      document.createElement("div"),
      {},
      {
        textModelService: {
          createModelReference: async (uri: monaco.Uri) => {
            // A compare's or a baseline's model is held, and is no file.
            const held = uri.scheme === "file" ? null : monaco.editor.getModel(uri);
            if (held) return { object: { textEditorModel: held }, dispose: () => undefined };

            const place = await loadQuery(placeQuery(uri.fsPath));
            const model = place && (await openModel(place));
            if (!model) throw new Error(`${uri.fsPath} could not be read`);

            return { object: { textEditorModel: model.model }, dispose: () => undefined };
          },
        },
        labelService,
      },
    )
    .dispose();
  // JSON gets its colors only: Monaco's other JSON features need a worker.
  jsonDefaults.setModeConfiguration({ tokens: true });
  // Monaco loads the grammar of its own languages at their first model, too late to draw a snippet.
  for (const id of ["json", "javascript", "typescript", "python", "markdown"])
    monaco.editor.createModel("", id).dispose();
  for (const { id, label, grammar, word } of LANGUAGES) {
    monaco.languages.register({ id, aliases: [label] });
    monaco.languages.setMonarchTokensProvider(id, grammar);
    monaco.languages.setLanguageConfiguration(id, { ...CONFIGURATION, wordPattern: word });
  }

  const commandBus = useEventBus(COMMAND_BUS);
  monaco.editor.registerCommand("pmt.palette", () => commandBus.emit("palette.open"));
  monaco.editor.registerCommand("pmt.files", () => commandBus.emit("editor.goToFile"));
  monaco.editor.registerCommand("pmt.back", () => step(-1));
  monaco.editor.registerCommand("pmt.forward", () => step(1));
  monaco.editor.registerCommand("pmt.ask", () => useAgentStore().ask());
  monaco.editor.registerCommand("pmt.step", (_accessor, direction: Direction) =>
    stepInEditor(direction),
  );
  monaco.editor.addKeybindingRules([
    ...STEP_KEYS.map((row) => ({
      ...row,
      command: "pmt.step",
      when: "editorTextFocus && !editorReadonly",
    })),
    // Ctrl+L asks the agent, in place of Monaco's own "select the line".
    { keybinding: monaco.KeyMod.CtrlCmd | monaco.KeyCode.KeyL, command: "pmt.ask" },
    { keybinding: monaco.KeyMod.CtrlCmd | monaco.KeyCode.KeyK, command: "pmt.palette" },
    {
      keybinding: monaco.KeyMod.CtrlCmd | monaco.KeyMod.Shift | monaco.KeyCode.KeyP,
      command: "pmt.palette",
    },
    { keybinding: monaco.KeyCode.F1, command: "pmt.palette" },
    { keybinding: monaco.KeyMod.CtrlCmd | monaco.KeyCode.KeyP, command: "pmt.files" },
    { keybinding: monaco.KeyMod.Alt | monaco.KeyCode.LeftArrow, command: "pmt.back" },
    { keybinding: monaco.KeyMod.Alt | monaco.KeyCode.RightArrow, command: "pmt.forward" },
  ]);
  document.fonts.addEventListener("loadingdone", () => monaco.editor.remeasureFonts());
  registerConflicts();
  setupModels();
  const settings = useSettingsStore();
  watch(() => settings.theme(), applyTheme, { immediate: true });
  void loadQuery(legendQuery).then((legend) => {
    const ids = LANGUAGES.map(({ id }) => id);
    registerProviders(ids, {
      tokenTypes: legend?.tokenTypes ?? [],
      tokenModifiers: legend?.tokenModifiers ?? [],
    });
  });
}

/** Undoes or redoes in the focused editor, with the whole step where that is part of one. */
function stepInEditor(direction: Direction): void {
  const focused = monaco.editor.getEditors().find((codeEditor) => codeEditor.hasTextFocus());
  const text = focused?.getModel();
  const model = text && findByText(text);
  if (model) void useUndoStore().go(direction, model);
  else void text?.[direction]();
}

/** describeLanguage returns the name Monaco knows an editor language by, such as Paradox Script or Markdown. */
export function describeLanguage(id: string): string {
  return (
    monaco.languages.getLanguages().find((language) => language.id === id)?.aliases?.[0] ??
    "Plain text"
  );
}

type Theme = ReturnType<ReturnType<typeof useSettingsStore>["theme"]>;

/** Applies Monaco's theme for the given page theme, and defines it first where it is new. */
function applyTheme(theme: Theme): void {
  const { family, dark, contrast } = theme;
  const id = `pmt-${family}-${dark ? "dark" : "light"}${contrast ? "-contrast" : ""}`;
  if (!defined.has(id)) {
    defined.add(id);
    monaco.editor.defineTheme(id, makeTheme(theme));
  }

  monaco.editor.setTheme(id);
  repaintModels();
}

/** editorOptions returns the Monaco editor options built from the settings. */
export function editorOptions(): editor.IStandaloneEditorConstructionOptions {
  const settings = useSettingsStore();

  return {
    ...settings.codeFont(),
    tabSize: Number(settings.value("code.indentation")),
    insertSpaces: settings.value("code.indentWith") === "spaces",
    "semanticHighlighting.enabled": true,
    automaticLayout: true,
    contextmenu: false,
    // A row of the explorer opens its file, and would be typed in as its path.
    dropIntoEditor: { enabled: false },
    hover: { enabled: "off" },
    fixedOverflowWidgets: true,
    wordBasedSuggestions: "off",
    suggest: { showIcons: false, preview: true },
    unicodeHighlight: { ambiguousCharacters: false, invisibleCharacters: false },
    scrollBeyondLastLine: false,
    glyphMargin: false,
    // Without this Monaco underlines problems only in files that can be typed in.
    renderValidationDecorations: "on",
    renderLineHighlight: "all",
    wordWrap: settings.isOn("code.wordWrap") ? "on" : "off",
    autoClosingBrackets: settings.isOn("code.closeBrackets") ? "languageDefined" : "never",
    autoClosingQuotes: settings.isOn("code.closeBrackets") ? "languageDefined" : "never",
    quickSuggestions: settings.isOn("code.complete")
      ? { other: true, comments: false, strings: true }
      : false,
    // PMT's inline suggestions and Copilot's each check their own setting.
    inlineSuggest: { enabled: settings.isOn("code.predict") || settings.isOn("agents.completion") },
    parameterHints: { enabled: settings.isOn("code.signature") },
    minimap: { enabled: settings.isOn("code.minimap") },
    folding: settings.isOn("code.folding"),
    guides: { indentation: settings.isOn("code.indentGuides"), bracketPairs: false },
    bracketPairColorization: { enabled: settings.isOn("code.bracketColors") },
    renderWhitespace: settings.isOn("code.whitespace") ? "all" : "selection",
  };
}

/**
 * Makes a Monaco theme from the given page theme's tokens. Monaco takes no CSS variables, so they are
 * read from a temporary element under that page theme.
 */
function makeTheme({ family, dark, contrast }: Theme): editor.IStandaloneThemeData {
  const probe = document.body.appendChild(document.createElement("div"));
  probe.dataset.theme = `${family}-${dark ? "dark" : "light"}`;
  probe.dataset.contrast = contrast ? "high" : "";
  const style = getComputedStyle(probe);
  // A token written as a mix of other tokens is worked out by the browser.
  // Every token is written out as six or eight hex digits: a built app's
  // CSS shortens #ff5555 to #f55, and Monaco refuses a rule's color in
  // three digits, which leaves the whole theme undrawn.
  const token = (key: string): string => {
    const color = style.getPropertyValue(`--${key}`).trim();
    if (!color) return color;
    probe.style.color = color;

    return new Color(style.color).to("srgb").toString({ format: "hex", collapse: false });
  };

  const rules = Object.entries(SYNTAX).map(([type, syntax]) => ({
    token: type,
    foreground: token(`syn-${syntax}`),
    // The color of a comment in a compare, in themes.css, hangs on no other type being italic.
    fontStyle: type === "comment" ? "italic" : "",
  }));
  const theme: editor.IStandaloneThemeData = {
    base: dark ? "vs-dark" : "vs",
    inherit: true,
    rules: [{ token: "", foreground: token("fg-1") }, ...rules],
    colors: buildColors(token, dark),
  };
  probe.remove();

  return theme;
}

/** buildColors builds the editor colors of a Monaco theme from the page theme's tokens. */
function buildColors(token: (key: string) => string, dark: boolean): Record<string, string> {
  const accent = token("accent");
  const clear = `${token("bg-0")}00`;
  // A page theme may define diff-add and diff-del; otherwise diffs use its green and red.
  const added = token("diff-add") || token("green");
  const removed = token("diff-del") || token("red");

  return {
    "editor.background": token("bg-0"),
    "editor.foreground": token("fg-1"),
    "editorGutter.background": token("bg-0"),
    "editorLineNumber.foreground": token("fg-3"),
    "editorLineNumber.activeForeground": token("fg-1"),
    "editorCursor.foreground": accent,
    "editor.lineHighlightBackground": token("bg-3"),
    "editor.lineHighlightBorder": token("caret-line"),
    "editor.selectionBackground": `${accent}40`,
    "editor.inactiveSelectionBackground": `${accent}26`,
    "editor.selectionHighlightBackground": `${accent}1f`,
    "editor.wordHighlightBackground": `${token("fg-3")}33`,
    "editor.findMatchBackground": `${accent}66`,
    "editor.findMatchHighlightBackground": `${accent}33`,
    "editorIndentGuide.background1": token("line-1"),
    "editorIndentGuide.activeBackground1": token("line-2"),
    "editorWhitespace.foreground": token("line-2"),
    "editorBracketHighlight.foreground1": token("bracket-1"),
    "editorBracketHighlight.foreground2": token("bracket-2"),
    "editorBracketHighlight.foreground3": token("bracket-3"),
    "editorBracketMatch.background": `${accent}26`,
    "editorBracketMatch.border": `${accent}80`,
    // Monaco has three severities, so a critical diagnostic has a decoration of ours over its error.
    "pmt.critical": token("red"),
    "editorError.foreground": token("orange"),
    "editorWarning.foreground": token("yellow"),
    "editorInfo.foreground": token("blue"),
    // The scrollbar and the minimap take the two other colors from the lines above by themselves.
    "editorOverviewRuler.errorForeground": token("orange"),
    "minimap.errorHighlight": token("orange"),
    "editorInlayHint.foreground": token("fg-3"),
    "editorInlayHint.background": new Color(token("bg-0"))
      .set("oklch.l", (lightness: number) => lightness - 0.04)
      .to("srgb")
      .toString({ format: "hex" }),
    "editorGhostText.foreground": token("fg-3"),
    "editorLink.activeForeground": token("link-text"),
    "editorLightBulb.foreground": token("orange"),
    "editorOverviewRuler.border": clear,
    "editorStickyScroll.background": token("bg-0"),
    "editorStickyScrollHover.background": token("bg-3"),
    "editorWidget.background": token("bg-3"),
    "editorWidget.foreground": token("fg-1"),
    "editorWidget.border": token("line-2"),
    "editorSuggestWidget.background": token("bg-3"),
    "editorSuggestWidget.border": token("line-2"),
    "editorSuggestWidget.selectedBackground": `${accent}26`,
    "editorSuggestWidget.highlightForeground": token("accent-text"),
    "editorSuggestWidget.focusHighlightForeground": token("accent-text"),
    "peekView.border": accent,
    "peekViewTitle.background": token("bg-2"),
    "peekViewTitleLabel.foreground": token("fg-1"),
    "peekViewTitleDescription.foreground": token("fg-3"),
    "peekViewResult.background": token("bg-1"),
    "peekViewResult.fileForeground": token("fg-1"),
    "peekViewResult.lineForeground": token("fg-2"),
    "peekViewResult.selectionBackground": `${accent}26`,
    "peekViewResult.selectionForeground": token("fg-1"),
    "peekViewResult.matchHighlightBackground": `${accent}40`,
    "peekViewEditor.background": token("bg-0"),
    "peekViewEditorGutter.background": token("bg-0"),
    "peekViewEditor.matchHighlightBackground": `${accent}40`,
    "input.background": token("bg-0"),
    "input.border": token("line-2"),
    "input.foreground": token("fg-1"),
    "inputOption.activeBorder": accent,
    "inputOption.activeBackground": `${accent}26`,
    focusBorder: accent,
    "list.hoverBackground": token("bg-4"),
    "list.activeSelectionBackground": `${accent}26`,
    "list.activeSelectionForeground": token("fg-1"),
    "list.focusBackground": `${accent}26`,
    "list.highlightForeground": token("accent-text"),
    "scrollbarSlider.background": `${token("line-2")}99`,
    "scrollbarSlider.hoverBackground": token("line-2"),
    "scrollbarSlider.activeBackground": token("fg-3"),
    "minimap.background": token("bg-0"),
    "widget.shadow": `${token(dark ? "bg-0" : "fg-1")}40`,
    "diffEditor.insertedLineBackground": `${added}26`,
    "diffEditor.removedLineBackground": `${removed}26`,
    "diffEditor.insertedTextBackground": `${added}33`,
    "diffEditor.removedTextBackground": `${removed}33`,
    // Monaco paints no gutter without these.
    "diffEditorGutter.insertedLineBackground": `${added}26`,
    "diffEditorGutter.removedLineBackground": `${removed}26`,
    "diffEditorOverview.insertedForeground": `${added}cc`,
    "diffEditorOverview.removedForeground": `${removed}cc`,
    "diffEditor.border": token("line-2"),
    "diffEditor.diagonalFill": token("line-2"),
    "diffEditor.unchangedRegionBackground": token("bg-2"),
    "diffEditor.unchangedRegionForeground": token("fg-2"),
    "diffEditor.unchangedCodeBackground": `${token("fg-3")}1a`,
    "diffEditor.move.border": token("blue"),
    "diffEditor.moveActive.border": accent,
    // The change bars' marks in the ruler (changes.ts).
    "pmt.changeAdded": added,
    "pmt.changeChanged": token("blue"),
    "pmt.changeRemoved": removed,
  };
}
