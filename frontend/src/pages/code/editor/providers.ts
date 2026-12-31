/** Monaco's language providers for the Paradox languages, each handing the editor service's answer to Monaco. */
import * as monaco from "monaco-editor/editor/editor.api";
import type { languages } from "monaco-editor";
import { watch } from "vue";

import { reportError } from "@/lib/feedback";
import { fileUrl } from "@/lib/file";
import { list, plural } from "@/lib/format";
import { loadQuery } from "@/lib/query";
import { placeQuery } from "@/queries/workspace";
import { toFixPrompt, useAgentStore } from "@/stores/agent";
import { useEditorStore } from "@/stores/editor";
import { useSettingsStore } from "@/stores/settings";
import { offerUndo, useUndoStore } from "@/stores/undo";
import { useWorkspaceStore } from "@/stores/workspace";
import type { Diagnostic } from "@internal/engine/jomini/models";
import type { Completion, DocumentSymbol, Fix } from "@services/editor/models";
import * as editorApi from "@services/editor/service";
import type { Place, Site } from "@services/workspace/models";

import { GROUP, registerSuggestions } from "./completion";
import { ask, fetchEdits, findByText } from "./models";

/** FIX_COMMAND is the id of the command a quick fix runs. */
const FIX_COMMAND = "pmt.applyFix";
/** ASK_COMMAND is the id of the command that asks the agent to fix problems. */
const ASK_COMMAND = "pmt.askFix";
/** HINT_SETTINGS holds the setting that turns off each kind of inlay hint, by Go's kind. Other kinds always show. */
const HINT_SETTINGS: Record<string, string> = { text: "code.textHints" };
/** PICTURE_WIDTH is the widest a completion's picture is drawn, in pixels. */
const PICTURE_WIDTH = 96;

/** SHOW_DETAILS is the editor action that opens the details beside the completion list while they are closed. */
export const SHOW_DETAILS: monaco.editor.IActionDescriptor = {
  id: "pmt.showSuggestionDetails",
  label: "Show the details beside the completion list",
  precondition: "suggestWidgetVisible && !suggestWidgetDetailsVisible",
  run: (codeEditor) => codeEditor.trigger("pmt", "toggleSuggestionDetails", null),
};

/** An ImageCompletion is a completion item that names an image file, kept with the file's full path. */
type ImageCompletion = languages.CompletionItem & { image?: string };

// The place of one file in each folder a peek lists, by the folder's URI.
const folders = new Map<string, Place>();
// The CSS rule that colors the dot before each file's name in a peek, by file path, and the sheet holding them.
const dots = new Map<string, string>();
const dotSheet = new CSSStyleSheet();

/** labelService gives Monaco its labels for files and folders. A folder a peek lists is labeled by its place. */
export const labelService = {
  getUriLabel: (uri: monaco.Uri): string => {
    const place = folders.get(uri.toString());
    if (place) return useWorkspaceStore().describeFolder(place);

    return uri.scheme === "file" ? uri.fsPath : uri.path;
  },
  getUriBasenameLabel: (uri: monaco.Uri): string => uri.path.slice(uri.path.lastIndexOf("/") + 1),
};

/** registerProviders registers every provider for the given languages, which must already be registered. */
export function registerProviders(
  languageIds: string[],
  legend: languages.SemanticTokensLegend,
): void {
  const selector = languageIds.map((language) => ({ language, scheme: "file" }));
  document.adoptedStyleSheets = [...document.adoptedStyleSheets, dotSheet];
  registerNavigation(selector);
  registerCompletion(selector);
  // A metadata.json descriptor has a quick fix too.
  registerWriting([...selector, { language: "json", scheme: "file" }]);
  registerDecoration(selector, legend);
}

/** registerNavigation registers definitions, references, rename, the outline and the opener for other files. */
function registerNavigation(selector: languages.LanguageFilter[]): void {
  monaco.languages.registerDefinitionProvider(selector, {
    provideDefinition: async (model, position) =>
      toLocations(
        await ask(model, () =>
          editorApi.Definition(model.uri.fsPath, position.lineNumber, position.column),
        ),
      ),
  });
  monaco.languages.registerReferenceProvider(selector, {
    provideReferences: async (model, position) =>
      toLocations(
        await ask(model, () =>
          editorApi.References(model.uri.fsPath, position.lineNumber, position.column),
        ),
      ),
  });
  monaco.languages.registerRenameProvider(selector, {
    resolveRenameLocation: async (model, position) => {
      const range = await ask(model, () =>
        editorApi.PrepareRename(model.uri.fsPath, position.lineNumber, position.column),
      );
      if (range) return { range, text: model.getValueInRange(range) };

      return {
        range: monaco.Range.fromPositions(position),
        text: "",
        rejectReason: "Nothing here can be renamed.",
      };
    },
    // Monaco would edit open files alone, so the rename is done here and Monaco is given no edits.
    provideRenameEdits: async (model, position, name, token) => {
      await rename(model, position, name, token).catch((error: unknown) =>
        reportError(error, "rename"),
      );

      return { edits: [] };
    },
  });
  monaco.languages.registerDocumentSymbolProvider(selector, {
    provideDocumentSymbols: async (model) =>
      ((await ask(model, () => editorApi.ListDocumentSymbols(model.uri.fsPath))) ?? []).map(
        toSymbol,
      ),
  });
  // An editor holds one model, so a definition in another file opens in a tab.
  monaco.editor.registerEditorOpener({
    openCodeEditor: (_source, resource, selection) => {
      void show(resource, selection);

      return true;
    },
  });
}

/**
 * registerCompletion registers completion, inline completion, the completion
 * agent's suggestions and signature help.
 */
function registerCompletion(selector: languages.LanguageFilter[]): void {
  const settings = useSettingsStore();
  monaco.languages.registerCompletionItemProvider(selector, {
    triggerCharacters: [".", "@", "$", ":", "["],
    provideCompletionItems: async (model, position) => {
      const { word, completions, cut } = await resolveCompletions(model, position);
      const rest = model.getLineContent(position.lineNumber).slice(word.endColumn - 1);
      // The rest of a chain may stand between the word and the operator.
      const hasOperator = /^(?:\.[^\s?!=<>]*)?\s*[?!=<>]/.test(rest);
      const range = new monaco.Range(
        position.lineNumber,
        word.startColumn,
        position.lineNumber,
        word.endColumn,
      );
      const snippet = monaco.languages.CompletionItemInsertTextRule.InsertAsSnippet;

      return {
        // Monaco asks again as typing narrows a list that Go cut short.
        incomplete: cut,
        suggestions: completions.map((completion): ImageCompletion => ({
          label: completion.label,
          kind: monaco.languages.CompletionItemKind.Property,
          insertText: hasOperator ? completion.label : completion.insert,
          insertTextRules: completion.snippet && !hasOperator ? snippet : undefined,
          detail: completion.detail,
          documentation: completion.description,
          sortText: String(Number.MAX_SAFE_INTEGER - completion.rank).padStart(16, "0"),
          range,
          image: completion.image,
        })),
      };
    },
    // Monaco opens the details beside the list only when asked, so the editor being typed in is asked to.
    resolveCompletionItem: async (item: ImageCompletion) => {
      const picture =
        item.image && settings.isOn("code.completionPictures")
          ? await fetchPicture(item.image)
          : "";
      if (!picture) return item;
      item.documentation = { value: `<img src="${picture}">`, supportHtml: true };
      void monaco.editor
        .getEditors()
        .find((codeEditor) => codeEditor.hasTextFocus())
        ?.getAction(SHOW_DETAILS.id)
        ?.run();

      return item;
    },
  });
  // PMT's ghost text gives way to the completion agent's.
  monaco.languages.registerInlineCompletionsProvider(selector, {
    groupId: "pmt",
    yieldsToGroupIds: [GROUP],
    provideInlineCompletions: async (model, position) => {
      // Monaco shows inline completions for Copilot's setting too.
      if (!settings.isOn("code.predict")) return { items: [] };
      const { word, completions } = await resolveCompletions(model, position);
      const top = completions[0];
      if (!top || !word.word || word.endColumn > position.column) return { items: [] };
      const range = new monaco.Range(
        position.lineNumber,
        word.startColumn,
        position.lineNumber,
        position.column,
      );

      return { items: [{ insertText: top.label, range }] };
    },
    disposeInlineCompletions: () => undefined,
  });
  registerSuggestions(selector);
  monaco.languages.registerSignatureHelpProvider(selector, {
    signatureHelpTriggerCharacters: [" ", "="],
    provideSignatureHelp: async (model, position) => {
      const signature = await ask(model, () =>
        editorApi.Signature(model.uri.fsPath, position.lineNumber, position.column),
      );
      if (!signature) return null;
      const parameters = (signature.parameters ?? []).map((label) => ({ label }));
      const value = {
        signatures: [{ label: signature.label, parameters }],
        activeSignature: 0,
        activeParameter: signature.active ?? -1,
      };

      return { value, dispose: () => undefined };
    },
  });
}

/** registerWriting registers formatting and quick fixes. */
function registerWriting(selector: languages.LanguageFilter[]): void {
  monaco.languages.registerDocumentFormattingEditProvider(selector, {
    provideDocumentFormattingEdits: (model, options) => {
      const fileModel = findByText(model);

      return fileModel
        ? fetchEdits(fileModel, model.getVersionId(), () =>
            editorApi.Format(model.uri.fsPath, options.tabSize, options.insertSpaces),
          )
        : [];
    },
  });
  monaco.languages.registerCodeActionProvider(selector, {
    provideCodeActions: async (model, _range, context) => {
      const none = { actions: [], dispose: () => undefined };
      if (!context.markers.length) return none;
      const fileModel = findByText(model);
      const diagnostics = (fileModel?.diagnostics ?? []).filter((diagnostic) =>
        context.markers.some(
          (marker) =>
            marker.code === diagnostic.code &&
            marker.startLineNumber === diagnostic.range.startLineNumber &&
            marker.startColumn === diagnostic.range.startColumn,
        ),
      );
      if (!fileModel || !diagnostics.length) return none;
      const fixes =
        (await ask(model, () => editorApi.ListFixes(model.uri.fsPath, diagnostics))) ?? [];
      const actions: languages.CodeAction[] = fixes.map((fix) => ({
        title: fix.title,
        kind: "quickfix",
        command: { id: FIX_COMMAND, title: fix.title, arguments: [fix] },
      }));
      // After PMT's own fixes, the agent used last is offered the diagnostics.
      const agent = useAgentStore().current;
      if (agent) {
        const title = `Fix with ${agent.name}`;
        const args = [fileModel.place, diagnostics];
        actions.push({
          title,
          kind: "quickfix",
          command: { id: ASK_COMMAND, title, arguments: args },
        });
      }

      return { actions, dispose: () => undefined };
    },
  });
  // The editor store runs a fix because a fix may create a file and place the caret.
  monaco.editor.registerCommand(
    FIX_COMMAND,
    (_accessor, fix: Fix) => void useEditorStore().applyFix(fix),
  );
  monaco.editor.registerCommand(ASK_COMMAND, (_accessor, place: Place, diagnostics: Diagnostic[]) =>
    useAgentStore().ask(toFixPrompt(place, diagnostics)),
  );
}

/** registerDecoration registers folding, inlay hints, colors and semantic tokens. */
function registerDecoration(
  selector: languages.LanguageFilter[],
  legend: languages.SemanticTokensLegend,
): void {
  monaco.languages.registerFoldingRangeProvider(selector, {
    provideFoldingRanges: async (model) =>
      ((await ask(model, () => editorApi.ListFolds(model.uri.fsPath))) ?? []).map(
        ({ start, end }) => ({ start, end }),
      ),
  });
  const settings = useSettingsStore();
  const hintsChanged = new monaco.Emitter<void>();
  watch(
    () => Object.values(HINT_SETTINGS).map((key) => settings.isOn(key)),
    () => hintsChanged.fire(),
  );
  monaco.languages.registerInlayHintsProvider(selector, {
    onDidChangeInlayHints: hintsChanged.event,
    provideInlayHints: async (model) => ({
      // An em space sets the hint further from the code than Monaco's own padding does.
      hints: ((await ask(model, () => editorApi.ListHints(model.uri.fsPath))) ?? [])
        .filter((hint) => {
          const key = HINT_SETTINGS[hint.kind];

          return !key || settings.isOn(key);
        })
        .map((hint) => ({
          label: `\u{2003}${hint.text}`,
          paddingLeft: true,
          position: { lineNumber: hint.line, column: hint.column },
        })),
      dispose: () => undefined,
    }),
  });
  monaco.languages.registerColorProvider(selector, {
    provideDocumentColors: async (model) =>
      ((await ask(model, () => editorApi.ListColorSites(model.uri.fsPath))) ?? []).map(
        ({ range, color }) => ({
          range,
          color: { red: color.r, green: color.g, blue: color.b, alpha: color.a },
        }),
      ),
    provideColorPresentations: async (model, { range, color }) => [
      {
        label: await ask(model, () =>
          editorApi.PresentColor(model.uri.fsPath, range, {
            r: color.red,
            g: color.green,
            b: color.blue,
            a: color.alpha,
          }),
        ),
      },
    ],
  });
  // Only the lines on screen are asked for, a moment after typing pauses.
  monaco.languages.registerDocumentRangeSemanticTokensProvider(selector, {
    getLegend: () => legend,
    provideDocumentRangeSemanticTokens: async (model, range) => {
      const tokens = await ask(model, () => editorApi.Tokens(model.uri.fsPath, range));

      return { data: Uint32Array.from(tokens ?? []) };
    },
  });
}

/**
 * Returns the completions at a position, whether Go cut their list short, and the word they replace:
 * what is typed up to the position, and past it to the next dot. Monaco keeps a list that is not cut.
 */
async function resolveCompletions(
  model: monaco.editor.ITextModel,
  position: monaco.Position,
): Promise<{ word: monaco.editor.IWordAtPosition; completions: Completion[]; cut: boolean }> {
  const typed = model.getWordUntilPosition(position);
  const whole = typed.word ? model.getWordAtPosition(position) : null;
  const past = whole?.word.slice(position.column - whole.startColumn).split(".")[0] ?? "";
  const word = { ...typed, endColumn: position.column + past.length };
  const { completions, cut } = await ask(model, () =>
    editorApi.Complete(model.uri.fsPath, position.lineNumber, position.column),
  );

  return { word, completions: completions ?? [], cut };
}

/**
 * fetchPicture returns the picture of an image file as a data URL, since Monaco's markdown refuses a relative one. It
 * is scaled down to keep the URL under the 100,000 characters Monaco's markdown takes, and is "" if the file cannot be
 * read.
 */
async function fetchPicture(path: string): Promise<string> {
  const response = await fetch(fileUrl(path, PICTURE_WIDTH));
  const bitmap = response.ok
    ? await createImageBitmap(await response.blob()).catch(() => null)
    : null;
  if (!bitmap) return "";
  const scale = Math.min(1, PICTURE_WIDTH / bitmap.width);
  const canvas = document.createElement("canvas");
  canvas.width = Math.round(bitmap.width * scale);
  canvas.height = Math.max(1, Math.round(bitmap.height * scale));
  canvas.getContext("2d")?.drawImage(bitmap, 0, 0, canvas.width, canvas.height);
  bitmap.close();

  return canvas.toDataURL();
}

/** show opens the file a Monaco resource names in a tab, at the given selection or position. */
async function show(
  resource: monaco.Uri,
  selection?: monaco.IRange | monaco.IPosition,
): Promise<void> {
  const place = await loadQuery(placeQuery(resource.fsPath));
  if (!place) return;
  const position =
    selection && "startLineNumber" in selection
      ? { lineNumber: selection.startLineNumber, column: selection.startColumn }
      : selection;
  useEditorStore().show(place, position);
}

/** toLocations turns Go's sites into Monaco's locations and records each file's place for the peek. */
function toLocations(sites: Site[] | null): languages.Location[] {
  const locations = (sites ?? []).map(({ place, range }) => ({ uri: markPlace(place), range }));
  dotSheet.replaceSync([...dots.values()].join("\n"));

  return locations;
}

/**
 * markPlace records the place of a file a peek may list and returns the file's URI. Monaco gives a peek's rows no hook,
 * so the dot's rule finds the row by the full path its label ends with.
 */
function markPlace(place: Place): monaco.Uri {
  const uri = monaco.Uri.file(place.path);
  folders.set(monaco.Uri.joinPath(uri, "..").toString(), place);
  const label = JSON.stringify(`full path ${uri.fsPath}`);
  const color = useWorkspaceStore().originColor(place.origin);
  dots.set(uri.fsPath, `.monaco-list-row[aria-label$=${label}] { --origin: ${color}; }`);

  return uri;
}

/**
 * Renames the key at a position in every file as one step, and names the localization keys that
 * stay. It changes nothing where the user moved on while Go looked for the files.
 */
async function rename(
  model: monaco.editor.ITextModel,
  position: monaco.Position,
  name: string,
  token: monaco.CancellationToken,
): Promise<void> {
  let kept: string[] = [];
  let skipped: string[] = [];
  const step = await useUndoStore().edit(`Renamed to ${name}`, async () => {
    const { edits, keptKeys, skippedMods } = await editorApi.Rename(
      model.uri.fsPath,
      position.lineNumber,
      position.column,
      name,
    );
    kept = keptKeys ?? [];
    skipped = (skippedMods ?? []).map(useWorkspaceStore().originName);

    return token.isCancellationRequested ? [] : edits;
  });
  if (!step) return;
  const sentences = [`${plural(step.parts.length, "file")} changed.`];
  if (kept.length) {
    const stays = kept.length === 1 ? "stays, since it is" : "stay, since they are";
    sentences.push(`${list(kept)} ${stays} read elsewhere too.`);
  }

  if (skipped.length) sentences.push(`Not renamed in disabled mods: ${list(skipped)}.`);

  offerUndo(step, step.label, sentences.join(" "));
}

/** toSymbol turns one of Go's document symbols and its children into Monaco's. */
function toSymbol(symbol: DocumentSymbol): languages.DocumentSymbol {
  return {
    name: symbol.name,
    detail: symbol.database,
    kind: monaco.languages.SymbolKind.Object,
    tags: [],
    range: symbol.range,
    selectionRange: symbol.nameRange,
    children: (symbol.children ?? []).map(toSymbol),
  };
}
