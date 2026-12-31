import { useDebounceFn } from "@vueuse/core";
import { Events } from "@wailsio/runtime";
import { union, uniqBy } from "es-toolkit";
import * as monaco from "monaco-editor/editor/editor.api";
import { shallowReactive } from "vue";

import { findAppWindow, THIS_WINDOW } from "@/app/windows";
import { confirm } from "@/lib/feedback";
import { isWithin } from "@/lib/file";
import { list, plural } from "@/lib/format";
import { loadQuery } from "@/lib/query";
import { type Colors, paintModel } from "@/lib/syntax";
import { legendQuery } from "@/queries/editor";
import { placeQuery } from "@/queries/workspace";
import { useEditorStore } from "@/stores/editor";
import { useWindowsStore } from "@/stores/windows";
import { useWorkspaceStore } from "@/stores/workspace";
import type { Diagnostic } from "@internal/engine/jomini/models";
import { Severity } from "@internal/facts/models";
import type { Encoding } from "@internal/files/models";
import * as editorApi from "@services/editor/service";
import type { Edit, FileText, Place } from "@services/workspace/models";
import * as workspace from "@services/workspace/service";

/** One open file in this window, shared by every tab that shows it. */
export interface Model {
  uri: string;
  place: Place;
  model: monaco.editor.ITextModel;
  encoding: Encoding;
  unsaved: boolean;
  caret: { line: number; column: number };
  /** The selected lines, or null when nothing is selected. */
  lines: { start: number; end: number } | null;
  diagnostics: Diagnostic[];
  /** Monaco's ids of the decorations of the critical ones. */
  criticalDecorations: string[];
  /** The hash of the disk's text that the model's was typed on. */
  hash: string;
  /** The file on the disk, where it changed under unsaved text, else null. */
  diskFile: FileText | null;
  /** The model's alternative version whose text is on the disk, or -1. */
  savedVersion: number;
  /** The model's version that Go has, or -1. */
  sentVersion: number;
  /** The hash of the text of that version. */
  textHash: string;
  /** Settles when the last of the model's sends, reads and writes has. */
  turn: Promise<unknown>;
  /** Tells that the edit being made is the disk's and not the user's. */
  isDiskEdit: boolean;
}

/**
 * Monaco's marker severity of each severity. Its fourth, the hint, is no use to us: F8 passes over a
 * hint, and the scrollbar and the minimap have no mark for one.
 */
const MARKER_SEVERITIES: Record<string, monaco.MarkerSeverity> = {
  critical: monaco.MarkerSeverity.Error,
  error: monaco.MarkerSeverity.Error,
  warning: monaco.MarkerSeverity.Warning,
  info: monaco.MarkerSeverity.Info,
};

/** Draws a critical diagnostic in red, over what Monaco draws for its marker. */
const CRITICAL_DECORATION: monaco.editor.IModelDecorationOptions = {
  className: "pmt-critical",
  showIfCollapsed: true,
  stickiness: monaco.editor.TrackedRangeStickiness.NeverGrowsWhenTypingAtEdges,
  // Monaco's own marks go up to 30.
  zIndex: 40,
  overviewRuler: {
    color: { id: "pmt.critical" },
    position: monaco.editor.OverviewRulerLane.Right,
  },
  minimap: { color: { id: "pmt.critical" }, position: monaco.editor.MinimapPosition.Inline },
};

// Each map and set is by folded path.
const models = shallowReactive(new Map<string, Model>());
const opening = new Map<string, Promise<Model | null>>();
const closedWhileOpening = new Map<string, boolean>();
const binaries = shallowReactive(new Set<string>());

export function setupModels(): void {
  // Go's buffers go with the workspace, and one that opens again needs the unsaved text anew.
  Events.On("workspace:closed", () => {
    for (const model of models.values()) {
      void takeTurn(model, () => {
        if (model.unsaved) model.sentVersion = -1;
      });
    }
  });
  Events.On("workspace:opened", () => {
    models.forEach((model) => void readAgain(model).then(() => judge(model)));
  });
  // A check turned on or off changes every open file's diagnostics. So does the
  // version a mod is compared from, and so do new patches of the game.
  Events.On("app:config-changed", ({ data }) => {
    if (!data || data === "settings" || data === "workspaces") judgeAll();
  });
  Events.On("patchcenter:updated", judgeAll);
  // A descriptor holds the game version its mod is made for.
  Events.On("workspace:file-changed", ({ data }) => {
    if (data?.some(({ descriptor }) => descriptor)) judgeAll();
  });
}

function judgeAll(): void {
  models.forEach((model) => void judge(model));
}

/**
 * Returns a file's model, or null for a binary file. Where there is none yet, one is made from the
 * file's text, with the caret at the start of the given line.
 */
export function openModel(place: Place, line = 1): Promise<Model | null> {
  const model = models.get(place.foldedPath);
  if (model) return Promise.resolve(model);
  closedWhileOpening.delete(place.foldedPath);
  let pending = opening.get(place.foldedPath);
  if (!pending) {
    pending = load(place, line).finally(() => opening.delete(place.foldedPath));
    opening.set(place.foldedPath, pending);
  }

  return pending;
}

export function findModel(key: string): Model | null {
  return models.get(key) ?? null;
}

export function isBinary(key: string): boolean {
  return binaries.has(key);
}

export function findByText(textModel: monaco.editor.ITextModel): Model | undefined {
  return [...models.values()].find((open) => open.model === textModel);
}

export function findByPath(path: string): Model | undefined {
  const textModel = monaco.editor.getModel(monaco.Uri.file(path));

  return textModel ? findByText(textModel) : undefined;
}

/** Applies edits to a model as one step of its undo. Returns the edits that take them back. */
export function applyEdits(model: Model, edits: Edit[]): Edit[] {
  if (!edits.length) return [];
  let inverse: Edit[] = [];
  model.model.pushStackElement();
  model.model.pushEditOperations(
    [],
    edits.map(({ range, text }) => ({ range, text })),
    (operations) => {
      inverse = operations;

      return null;
    },
  );
  model.model.pushStackElement();

  return inverse;
}

/** Asks Go a question about a file, once Go has the newest text of the file's model. */
export async function ask<T>(
  textModel: monaco.editor.ITextModel,
  question: () => Promise<T>,
): Promise<T> {
  const model = findByText(textModel);
  if (model) await flushText(model);

  return question();
}

/** Asks Go for edits of the given version of a model's text. Returns none if the text changes. */
export async function fetchEdits(
  model: Model,
  version: number,
  question: () => Promise<Edit[] | null>,
): Promise<Edit[]> {
  // Go may have another text: the disk's where the model was never typed in, or another service's.
  await takeTurn(model, () => sendText(model, -1));
  const edits = isAtVersion(model, version) ? await question() : null;

  return edits && isAtVersion(model, version) ? edits : [];
}

/**
 * Saves a model's text, in the file's own encoding unless another is given. Where the disk's text
 * changed since it was typed on, the file's bar asks which of the two to keep, and nothing is saved.
 */
export function save(model: Model, encoding?: Encoding): Promise<void> {
  return takeTurn(model, () => writeUnchanged(model, encoding));
}

/** Saves a model's text over whatever the disk has. */
export function keepMine(model: Model): Promise<void> {
  return takeTurn(model, () => write(model));
}

/** Drops a model's unsaved text for the disk's that changed under it. */
export function keepDisk(model: Model): Promise<void> {
  return takeTurn(model, () => {
    if (model.diskFile) takeDisk(model, model.diskFile);
  });
}

/**
 * Closes a file's model, and Go's buffer of it unless that keeps its text for another app window. A
 * model still opening closes once it has opened.
 */
export function closeModel(key: string, keepsText = false): void {
  const model = models.get(key);
  if (!model) {
    if (opening.has(key)) closedWhileOpening.set(key, keepsText);

    return;
  }

  model.model.dispose();
  if (!keepsText) void takeTurn(model, () => editorApi.CloseFile(model.place.path));
}

/** Moves a file's model to the file's new place, with its text, caret and unsaved state. */
export function renameModel(key: string, place: Place): void {
  const old = models.get(key);
  if (!old) return;
  const text = old.model.getValue();
  closeModel(key);
  void judge(buildModel(place, { ...old, text }));
}

/**
 * Asks as `askToSave` does about the unsaved files of every app window, or of one origin alone.
 */
export async function saveUnsaved(
  action: string,
  origin = "",
  consequence?: string,
): Promise<boolean> {
  // Go has no text while no workspace is open, and an answer would wait for one that is opening.
  const isOpen = useWorkspaceStore().isOpen();
  const holders = isOpen ? [] : describeHolders();
  if (holders.length) {
    const title = `${action} without saving?`;
    const body = `${list(holders)} may hold text that is not saved. It can be saved once the workspace is open.`;

    return (await confirm.open({ title, body, confirm: "Go on" })) === true;
  }

  const unsaved = isOpen ? await listUnsaved() : unsavedModels().map(({ place }) => place);

  return askToSave(
    unsaved.filter((place) => !origin || place.origin === origin),
    action,
    consequence,
  );
}

/** Lists the unsaved files of every app window. */
export async function listUnsaved(): Promise<Place[]> {
  const own = unsavedModels().map((model) => model.place);

  return uniqBy([...own, ...((await workspace.ListUnsaved()) ?? [])], (place) => place.foldedPath);
}

/** Names files in a sentence, the first four of them if there are more. */
export function nameFiles(paths: string[]): string {
  return list(paths.length > 4 ? [...paths.slice(0, 4), `${paths.length - 4} more`] : paths);
}

/**
 * Asks whether to save files before an action that drops their unsaved text, such as "Closing PMT".
 * The question ends with the given consequence of not saving. Returns false if the user cancels, or
 * if a file changed on disk and must be looked at first.
 */
export async function askToSave(
  unsaved: Place[],
  action: string,
  consequence = `${action} without saving drops them.`,
): Promise<boolean> {
  if (!unsaved.length) return true;
  const names = nameFiles(unsaved.map((place) => place.relativePath));
  const choice = await confirm.open({
    title: `Save ${plural(unsaved.length, "file")}?`,
    body: `${names} ${unsaved.length === 1 ? "has" : "have"} changes not saved. ${consequence}`,
    confirm: "Save",
    alternative: "Don't save",
  });
  if (choice !== true) return choice !== false;

  const areSaved = await Promise.all(unsaved.map(saveFile));
  const changed = unsaved.find((_, index) => !areSaved[index]);
  if (changed) useEditorStore().show(changed);

  return !changed;
}

/**
 * Describes the app windows with editors, this one among them only if it has unsaved text. Returns
 * none where no other has editors, or no workspace was opened.
 */
function describeHolders(): string[] {
  const windows = useWindowsStore();
  if (!useWorkspaceStore().activeId()) return [];
  const names = union(["code"], windows.listWindows());
  const holders = names.filter((name) => findAppWindow(name)?.hasEditors);
  const others = holders.filter((name) => windows.findHolder(name) !== THIS_WINDOW);
  const shown = others.length && unsavedModels().length ? holders : others;

  return shown.map(windows.describeWindow);
}

/**
 * Saves a file's unsaved text, which another app window may have open. Returns false, with nothing
 * saved, where the disk's text changed under it.
 */
async function saveFile(place: Place): Promise<boolean> {
  const model = models.get(place.foldedPath);
  if (model?.unsaved) {
    await save(model);

    return !model.diskFile;
  }

  const { text, unsaved } = await workspace.Read(place.path);
  if (unsaved?.diskChanged) return false;
  if (unsaved) await workspace.Write(place.path, { text: unsaved.text, encoding: text.encoding });

  return true;
}

export function unsavedModels(): Model[] {
  return [...models.values()].filter((model) => model.unsaved);
}

export function repaintModels(): void {
  models.forEach((model) => {
    void ask(model.model, () => fetchColors(model.place)).then(
      (colors) => colors && paintModel(model.model, colors, false),
    );
  });
}

/** Reads the open files at the given paths, and in the folders among them, from the disk again. */
export async function applyChanges(paths: string[]): Promise<void> {
  const places = await Promise.all(paths.map((path) => loadQuery(placeQuery(path))));
  const changed = [...models.values()].filter((model) =>
    places.some((place) => place && isWithin(place.foldedPath, model.place.foldedPath)),
  );
  await Promise.all(changed.map(readAgain));
}

/** Reads a model's file again. A file that cannot be read keeps the text it has here. */
function readAgain(model: Model): Promise<void> {
  return takeTurn(model, () => readDisk(model)).catch(() => undefined);
}

/** Makes a file's model, in Go's colors from the start, since an editor shows it at once. */
async function load(place: Place, line: number): Promise<Model | null> {
  const [file, colors] = await Promise.all([workspace.Read(place.path), fetchColors(place)]);
  if (file.binary) {
    binaries.add(place.foldedPath);

    return null;
  }

  binaries.delete(place.foldedPath);
  const model = buildModel(place, {
    text: file.unsaved?.text ?? file.text.text,
    hash: file.unsaved?.hash ?? file.hash,
    encoding: file.text.encoding,
    unsaved: !!file.unsaved,
    diskFile: file.unsaved?.diskChanged ? file : null,
    caret: { line, column: 1 },
  });
  if (colors) paintModel(model.model, colors, false);
  const keepsText = closedWhileOpening.get(place.foldedPath);
  if (closedWhileOpening.delete(place.foldedPath)) closeModel(place.foldedPath, keepsText);
  else void judge(model);

  return model;
}

/** A range past the end of any text, which Go reads as all of it. */
const WHOLE = {
  startLineNumber: 1,
  startColumn: 1,
  endLineNumber: Number.MAX_SAFE_INTEGER,
  endColumn: Number.MAX_SAFE_INTEGER,
};

/** Asks Go for a whole file's colors. Returns null for a file it has none for. */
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

function buildModel(
  place: Place,
  start: Pick<Model, "hash" | "encoding" | "unsaved" | "diskFile" | "caret"> & { text: string },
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
    caret: start.caret,
    lines: null,
    diagnostics: [],
    criticalDecorations: [],
    hash: start.hash,
    diskFile: start.diskFile,
    savedVersion: start.unsaved ? -1 : textModel.getAlternativeVersionId(),
    sentVersion: start.unsaved ? -1 : textModel.getVersionId(),
    textHash: start.unsaved ? "" : start.hash,
    turn: Promise.resolve(),
    isDiskEdit: false,
  });
  const judgeAfterPause = useDebounceFn(() => judge(model), 300);
  textModel.onDidChangeContent(() => {
    // A file that is never written to is never unsaved.
    model.unsaved = !place.readOnly && textModel.getAlternativeVersionId() !== model.savedVersion;
    void judgeAfterPause();
  });
  textModel.onWillDispose(() => models.delete(place.foldedPath));
  models.set(place.foldedPath, model);

  return model;
}

/**
 * Does work after the work before it. What sends, reads or writes a model runs in a turn of it, so
 * that no older text of its file lands on a newer.
 */
export function takeTurn<T>(
  holder: { turn: Promise<unknown> },
  work: () => T | Promise<T>,
): Promise<T> {
  const turn = holder.turn.then(work);
  holder.turn = turn.catch(() => undefined);

  return turn;
}

/** Waits until Go has the newest text of every open file. */
export async function flushTexts(): Promise<void> {
  await Promise.all([...models.values()].map(flushText));
}

function flushText(model: Model): Promise<void> {
  return takeTurn(model, () => sendText(model));
}

/** Sends Go a model's text, unless it is the version Go is known to have. */
export async function sendText(model: Model, known = model.sentVersion): Promise<void> {
  if (model.model.isDisposed()) return;
  const version = model.model.getVersionId();
  if (version === known) return;
  model.textHash = await editorApi.SetText(model.place.path, model.model.getValue(), model.hash);
  model.sentVersion = version;
}

/** Tells whether a model and Go's text of it are both still at the given version. */
export function isAtVersion(model: Model, version: number): boolean {
  return (
    !model.model.isDisposed() &&
    model.sentVersion === version &&
    model.model.getVersionId() === version
  );
}

/** Takes the disk's text, or keeps the disk's file beside unsaved text that it changed under. */
async function readDisk(model: Model): Promise<void> {
  // Go may have lost the text, as when the app window that handed the file over closes it late.
  await sendText(model, model.unsaved ? -1 : model.sentVersion);
  const version = model.sentVersion;
  const file = await workspace.Read(model.place.path);
  if (model.model.isDisposed()) return;
  if (file.binary) throw new Error(`${model.place.path} is no longer a text file`);
  if (file.unsaved) model.diskFile = file.unsaved.diskChanged ? file : null;
  else if (isAtVersion(model, version)) takeDisk(model, file);
  // Go answered for a text that is no longer the model's.
  else await readDisk(model);
}

/** Gives a model the disk's text, as one step of its undo. The model then counts as saved. */
function takeDisk(model: Model, { text, hash }: FileText): void {
  model.encoding = text.encoding;
  if (hash !== model.hash) {
    model.hash = hash;
    model.isDiskEdit = true;
    applyEdits(model, [{ range: model.model.getFullModelRange(), text: text.text }]);
    model.isDiskEdit = false;
  }

  model.savedVersion = model.model.getAlternativeVersionId();
  model.unsaved = false;
  model.diskFile = null;
}

/** Writes a model's text to the disk, unless the disk's changed under it. */
export async function writeUnchanged(model: Model, encoding?: Encoding): Promise<void> {
  await readDisk(model);
  if (!model.diskFile) await write(model, encoding);
}

/** Writes a model's text to the disk. A model typed in meanwhile stays unsaved. */
async function write(model: Model, encoding = model.encoding): Promise<void> {
  // Go's buffer must have the text that is written, or it would count as unsaved.
  await sendText(model);
  if (model.model.isDisposed()) return;
  const text = model.model.getValue();
  const version = model.model.getAlternativeVersionId();
  const hash = await workspace.Write(model.place.path, { text, encoding });
  if (model.model.isDisposed()) return;
  model.hash = hash;
  model.encoding = encoding;
  model.savedVersion = version;
  model.unsaved = model.model.getAlternativeVersionId() !== version;
  model.diskFile = null;
  models.forEach((other) => {
    if (other !== model) void judge(other);
  });
}

/** Shows Go's diagnostics of a model as its markers. An answer for an older text is dropped. */
async function judge(model: Model): Promise<void> {
  await flushText(model);
  const version = model.sentVersion;
  const diagnostics = (await editorApi.Judge(model.place.path)) ?? [];
  if (!isAtVersion(model, version)) return;
  model.diagnostics = diagnostics;
  const markers = diagnostics.map((diagnostic) => ({
    ...diagnostic.range,
    severity: MARKER_SEVERITIES[diagnostic.severity] ?? monaco.MarkerSeverity.Info,
    message: diagnostic.sentence,
    code: diagnostic.code,
  }));
  monaco.editor.setModelMarkers(model.model, "pmt", markers);
  model.criticalDecorations = model.model.deltaDecorations(
    model.criticalDecorations,
    diagnostics
      .filter(({ severity }) => severity === Severity.SeverityCritical)
      .map(({ range }) => ({ range: widen(model, range), options: CRITICAL_DECORATION })),
  );
}

/** Returns the word at an empty range, which Monaco underlines whole, and any other range as it is. */
function widen(model: Model, range: monaco.IRange): monaco.IRange {
  if (!monaco.Range.isEmpty(range)) return range;
  const start = { lineNumber: range.startLineNumber, column: range.startColumn };
  const word = model.model.getWordAtPosition(start);

  return word ? { ...range, startColumn: word.startColumn, endColumn: word.endColumn } : range;
}
