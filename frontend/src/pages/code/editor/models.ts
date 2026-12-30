/** The open files of this window: Monaco text models that show Go's problems and follow their files on disk. */
import { useQueryCache } from "@pinia/colada";
import { useDebounceFn } from "@vueuse/core";
import { Events } from "@wailsio/runtime";
import * as monaco from "monaco-editor/editor/editor.api";
import { shallowReactive } from "vue";

import { confirm } from "@/lib/feedback";
import { list, plural } from "@/lib/format";
import { loadQuery } from "@/lib/query";
import { type Colors, paintModel } from "@/lib/syntax";
import { EDITOR_QUERY_KEYS, legendQuery } from "@/queries/editor";
import { VISUAL_QUERY_KEYS } from "@/queries/visual";
import { fileQuery, placeQuery } from "@/queries/workspace";
import { useSearchStore } from "@/stores/search";
import type { Diagnostic } from "@internal/engine/jomini/models";
import type { Encoding, Text } from "@internal/files/models";
import * as editorApi from "@services/editor/service";
import type { Edit, Place } from "@services/workspace/models";
import * as workspace from "@services/workspace/service";

/** A Model is one open file in this window, shared by every tab that shows it. */
export interface Model {
  uri: string;
  place: Place;
  model: monaco.editor.ITextModel;
  encoding: Encoding;
  unsaved: boolean;
  caret: { line: number; column: number };
  lines: { start: number; end: number } | null; // the selected lines; null when nothing is selected
  diagnostics: Diagnostic[];
  diskText: Text | null; // the new disk text when the file changed on disk under unsaved text; null otherwise
  disk: { version: number; text: string }; // the version and text last loaded from or saved to disk
  sync: () => Promise<Diagnostic[]>; // sends the text to Go once edits pause
  syncVersion: number; // the text version Go holds; -1 if it holds none of this window's
  isDiskEdit: boolean; // true while the disk's text is applied to the model: that edit is not the user's
}

/** MARKER_SEVERITIES holds Monaco's marker severity of each severity. Monaco has one for both critical and error. */
const MARKER_SEVERITIES: Record<string, monaco.MarkerSeverity> = {
  critical: monaco.MarkerSeverity.Error,
  error: monaco.MarkerSeverity.Error,
  warning: monaco.MarkerSeverity.Warning,
  info: monaco.MarkerSeverity.Info,
};

const models = shallowReactive(new Map<string, Model>());
/** opening holds the loads under way, by folded path. */
const opening = new Map<string, Promise<Model>>();
/** doomed holds the folded paths closed while their model was loading. */
const doomed = new Set<string>();

/** setupModels keeps the models in step with the workspace and the settings. */
export function setupModels(): void {
  Events.On("workspace:opened", () => {
    models.forEach((model) => {
      model.syncVersion = -1;
      void (model.unsaved ? syncText(model) : judge(model));
    });
  });
  // A check turned on or off changes every open file's diagnostics. So does the
  // version a mod is compared from, and so do new patches of the game.
  Events.On("app:config-changed", ({ data }) => {
    if (!data || data === "settings" || data === "workspaces")
      models.forEach((model) => void judge(model));
  });
  Events.On("patchcenter:updated", () => models.forEach((model) => void judge(model)));
  // A descriptor holds the game version its mod is made for.
  Events.On("workspace:file-changed", ({ data }) => {
    if (data?.some(({ descriptor }) => descriptor)) models.forEach((model) => void judge(model));
  });
}

/** openModel returns a file's model, loading its text if needed. A file has one model. */
export function openModel(place: Place): Promise<Model> {
  const model = models.get(place.foldedPath);
  if (model) return Promise.resolve(model);
  doomed.delete(place.foldedPath);
  let pending = opening.get(place.foldedPath);
  if (!pending) {
    pending = load(place).finally(() => opening.delete(place.foldedPath));
    opening.set(place.foldedPath, pending);
  }

  return pending;
}

export function findModel(key: string): Model | null {
  return models.get(key) ?? null;
}

/** applyEdits applies edits to a model as one undoable step. An empty list does nothing. */
export function applyEdits(model: Model, edits: Edit[]): void {
  if (!edits.length) return;
  model.model.pushStackElement();
  model.model.pushEditOperations(
    [],
    edits.map(({ range, text }) => ({ range, text })),
    () => null,
  );
  model.model.pushStackElement();
}

/** syncText sends a model's text to Go once edits pause and returns its diagnostics. A replaced call returns none. */
export async function syncText(model: Model): Promise<Diagnostic[]> {
  return (await model.sync()) ?? [];
}

/** flushText sends a model's text to Go now, unless Go already holds its latest. */
export async function flushText(model: Model): Promise<void> {
  if (model.syncVersion !== model.model.getVersionId()) await sendText(model);
}

/** save writes a model's text to disk. The model stays unsaved if it was edited during the write. */
export async function save(model: Model): Promise<void> {
  const text = model.model.getValue();
  const version = model.model.getAlternativeVersionId();
  await workspace.Write(model.place.path, { text, encoding: model.encoding });
  model.disk = { version, text };
  model.unsaved = model.model.getAlternativeVersionId() !== version;
  model.diskText = null;
  await Promise.all([...models.values()].filter((other) => other !== model).map(judge));
}

/** closeModel closes a file's model and has Go drop its text. A model still loading closes once it has loaded. */
export function closeModel(key: string): void {
  const model = models.get(key);
  if (!model) {
    if (opening.has(key)) doomed.add(key);

    return;
  }

  model.model.dispose();
  void editorApi.CloseFile(model.place.path);
}

/** renameModel moves a file's model to the file's new place, keeping its text, caret and unsaved state. */
export function renameModel(key: string, place: Place): void {
  const old = models.get(key);
  if (!old) return;
  const text = old.model.getValue();
  closeModel(key);
  const model = buildModel(place, {
    text,
    disk: old.disk.text,
    encoding: old.encoding,
    unsaved: old.unsaved,
  });
  model.caret = old.caret;
  void (model.unsaved ? syncText(model) : judge(model));
}

/**
 * saveUnsaved asks whether to save the unsaved models before the given action, such as "Closing PMT". It returns false
 * if the user cancels.
 */
export async function saveUnsaved(action: string): Promise<boolean> {
  const unsaved = unsavedModels();
  if (!unsaved.length) return true;
  const names = unsaved.slice(0, 4).map((model) => model.place.relativePath);
  if (unsaved.length > 4) names.push(`${unsaved.length - 4} more`);
  const choice = await confirm.open({
    title: `Save ${plural(unsaved.length, "file")}?`,
    body: `${list(names)} ${unsaved.length === 1 ? "has" : "have"} changes not saved. ${action} without saving drops them.`,
    confirm: "Save",
    alternative: "Don't save",
  });
  if (choice === true) await Promise.all(unsaved.map(save));

  return choice !== false;
}

export function unsavedModels(): Model[] {
  return [...models.values()].filter((model) => model.unsaved);
}

/**
 * load reads a file and makes its model, already in Go's colors, since an
 * editor shows a model the moment it is made. A draft Go still holds comes
 * back as unsaved text.
 */
async function load(place: Place): Promise<Model> {
  const cache = useQueryCache();
  const [{ data: file }, colors] = await Promise.all([
    cache.fetch(cache.ensure(fileQuery(place.path))),
    fetchColors(place),
  ]);
  if (!file) throw new Error(`${place.path} could not be read`);
  const model = buildModel(place, {
    text: file.draft || file.text.text,
    disk: file.text.text,
    encoding: file.text.encoding,
    unsaved: !!file.draft,
  });
  if (colors) paintModel(model.model, colors, false);
  if (doomed.delete(place.foldedPath)) closeModel(place.foldedPath);
  else void judge(model);

  return model;
}

/** repaintModels sets every open file's colors again, for a new theme. */
export function repaintModels(): void {
  models.forEach((model) => {
    void fetchColors(model.place).then(
      (colors) => colors && paintModel(model.model, colors, false),
    );
  });
}

/** WHOLE is a range past the end of any text, which Go reads as all of it. */
const WHOLE = {
  startLineNumber: 1,
  startColumn: 1,
  endLineNumber: Number.MAX_SAFE_INTEGER,
  endColumn: Number.MAX_SAFE_INTEGER,
};

/**
 * fetchColors asks Go for a whole file's colors, as Go holds the file. It
 * returns null for a file of no Paradox language, which has none, and for
 * one Go cannot color.
 */
async function fetchColors(place: Place): Promise<Colors | null> {
  if (!place.language.startsWith("paradox-")) return null;
  const [legend, data] = await Promise.all([
    loadQuery(legendQuery),
    editorApi.Tokens(place.path, WHOLE).catch(() => null),
  ]);
  if (!legend || !data) return null;

  return {
    legend: { tokenTypes: legend.tokenTypes ?? [], tokenModifiers: legend.tokenModifiers ?? [] },
    data,
  };
}

/** buildModel makes a file's Model, reusing the Monaco text model already at the file's URI if there is one. */
function buildModel(
  place: Place,
  start: { text: string; disk: string; encoding: Encoding; unsaved: boolean },
): Model {
  const uri = monaco.Uri.file(place.path);
  const textModel =
    monaco.editor.getModel(uri) ?? monaco.editor.createModel(start.text, place.language, uri);
  const model: Model = shallowReactive<Model>({
    uri: uri.toString(),
    place,
    model: textModel,
    encoding: start.encoding,
    unsaved: start.unsaved,
    caret: { line: 1, column: 1 },
    lines: null,
    diagnostics: [],
    diskText: null,
    disk: { version: start.unsaved ? -1 : textModel.getAlternativeVersionId(), text: start.disk },
    sync: useDebounceFn((): Promise<Diagnostic[]> => sendText(model), 300),
    syncVersion: start.unsaved ? -1 : textModel.getVersionId(),
    isDiskEdit: false,
  });
  textModel.onDidChangeContent(() => {
    // a file no change is written to is never unsaved
    model.unsaved = !place.readOnly && textModel.getAlternativeVersionId() !== model.disk.version;
    void syncText(model);
  });
  textModel.onWillDispose(() => models.delete(place.foldedPath));
  models.set(place.foldedPath, model);

  return model;
}

/** sendText sends a model's text to Go and shows its diagnostics as markers. It sends nothing Go holds already. */
async function sendText(model: Model): Promise<Diagnostic[]> {
  if (model.model.isDisposed()) return [];
  if (model.syncVersion === model.model.getVersionId()) return model.diagnostics;
  model.syncVersion = model.model.getVersionId();
  const diagnostics = (await editorApi.SetText(model.place.path, model.model.getValue())) ?? [];
  setMarkers(model, diagnostics);

  // The drawn pictures, the outline and the search's hits follow the new text.
  const cache = useQueryCache();
  void cache.invalidateQueries({ key: VISUAL_QUERY_KEYS.coats(model.place.path) });
  void cache.invalidateQueries({ key: EDITOR_QUERY_KEYS.outline(model.place.path) });
  useSearchStore().refresh(model.place.path);

  return diagnostics;
}

/** judge asks Go for a model's diagnostics and shows them as its markers. */
async function judge(model: Model): Promise<void> {
  setMarkers(model, (await editorApi.Judge(model.place.path)) ?? []);
}

/** setMarkers keeps a model's diagnostics and shows them as its markers. A disposed model is left alone. */
function setMarkers(model: Model, diagnostics: Diagnostic[]): void {
  if (model.model.isDisposed()) return;
  model.diagnostics = diagnostics;
  const markers = diagnostics.map((diagnostic) => ({
    ...diagnostic.range,
    severity: MARKER_SEVERITIES[diagnostic.severity] ?? monaco.MarkerSeverity.Info,
    message: diagnostic.sentence,
    code: diagnostic.code,
  }));
  monaco.editor.setModelMarkers(model.model, "pmt", markers);
}

/**
 * applyChange applies a change on disk to its file's model. A model with unsaved text keeps the disk text beside its
 * own until the user picks one.
 */
export async function applyChange(path: string): Promise<void> {
  const place = await loadQuery(placeQuery(path));
  const model = place && models.get(place.foldedPath);
  if (!model) return;
  const cache = useQueryCache();
  const { data: file } = await cache.fetch(cache.ensure(fileQuery(path)));
  if (!file) return;
  // A write this window made arrives as a change too.
  if (file.text.text === model.disk.text) model.diskText = null;
  else if (model.unsaved) model.diskText = file.text;
  else setText(model, file.text);
}

/** setText replaces a model's text with text from disk, as one undoable edit. The model then counts as saved. */
export function setText(model: Model, text: Text): void {
  model.isDiskEdit = true;
  applyEdits(model, [{ range: model.model.getFullModelRange(), text: text.text }]);
  model.isDiskEdit = false;
  model.encoding = text.encoding;
  model.disk = { version: model.model.getAlternativeVersionId(), text: text.text };
  model.unsaved = false;
  model.diskText = null;
}
