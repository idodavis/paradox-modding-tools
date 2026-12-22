import type { UseQueryOptions } from "@pinia/colada";
import { Events } from "@wailsio/runtime";
import * as monaco from "monaco-editor/editor/editor.api";
import { defineStore } from "pinia";
import { nextTick, shallowRef, triggerRef } from "vue";

import { formatError } from "@/lib/format";
import { readQuery } from "@/lib/query";
import { findLanguage, paintModel, SCRIPT_LANGUAGE_IDS } from "@/lib/syntax";
import { useToasts } from "@/lib/useToasts";
import { tokensQuery } from "@/queries/editor";
import type { TextLines, TextPosition, TextVersion } from "@/queries/editor";
import { WorkspaceTextChanged } from "@events";
import type { Encoding } from "@internal/files";
import { Service } from "@services/workspace";
import type { TextChange, TextEdit, TextState } from "@services/workspace";

/** One open file's model, with how its text stands to its file. */
interface OpenModel {
  model: monaco.editor.ITextModel;
  textState: TextState;
  encoding: Encoding;
}

/**
 * How one file's model follows Go's text. A tab holds it from openModel to closeModel, and reads
 * its path alone.
 */
export interface ModelSync {
  /** The file's path, which a move changes. */
  path: string;
  /** How many tabs of this app window show the file. */
  tabCount: number;
  /** Settles once Go has answered the opening. */
  opening: Promise<void>;
  /** Whether Go counts a tab of this app window for the text. */
  isOpen: boolean;
  /** The typed edits Go has not been sent yet, each the edits of one change of the model. */
  unsentEdits: TextEdit[][];
  /** Settles once Go has answered for every typed edit on its way; undefined while none is. */
  sending: Promise<void> | undefined;
  /** What Go told of while typed edits were on their way, or before the model was made. */
  waitingChanges: TextChange[];
}

/**
 * The models of the files this app window has open, one for a file whatever number of tabs show
 * it. Go keeps each text: what is typed goes to it with every change, and what changes it without
 * typing comes back as edits, which the editor's own undo takes back.
 */
export const useModelsStore = defineStore("models", () => {
  const openModels = shallowRef(new Map<string, OpenModel>());
  /** Why a file could not be opened as text, by its path. */
  const openFailures = shallowRef(new Map<string, string>());

  /** Each open file's sync, by the path the file has now. */
  const syncs = new Map<string, ModelSync>();
  let isApplying = false;

  Events.On(WorkspaceTextChanged, (appEvent) => {
    const textChange = appEvent.data;
    const sync = syncs.get(textChange.path);
    if (sync === undefined) {
      return;
    }

    if (sync.sending !== undefined || !openModels.value.has(sync.path)) {
      sync.waitingChanges.push(textChange);
    } else {
      applyChange(sync, textChange);
    }
  });

  const { showError } = useToasts();

  /** Paints every model again, as a new theme asks: Monaco keeps a theme's colors with each word. */
  function repaintModels() {
    for (const { model } of openModels.value.values()) {
      void repaintModel(model);
    }
  }

  /**
   * Opens a file's model for one tab, and returns its sync, which the tab gives to closeModel. The
   * sync stays the file's own where the file moves, so the tab reads the model by the sync's path.
   */
  function openModel(path: string) {
    const open = syncs.get(path);
    if (open !== undefined) {
      open.tabCount++;

      return open;
    }

    const sync: ModelSync = {
      path,
      tabCount: 1,
      opening: Promise.resolve(),
      isOpen: false,
      unsentEdits: [],
      sending: undefined,
      waitingChanges: [],
    };
    syncs.set(path, sync);
    sync.opening = openText(sync);

    return sync;
  }

  /** Closes a file's model for one tab, by the sync that opening it gave. */
  async function closeModel(sync: ModelSync) {
    if (--sync.tabCount > 0) {
      return;
    }

    syncs.delete(sync.path);

    await sync.opening;
    openModels.value.get(sync.path)?.model.dispose();
    openModels.value.delete(sync.path);
    openFailures.value.delete(sync.path);
    triggerRef(openModels);
    triggerRef(openFailures);

    if (sync.isOpen) {
      await Service.CloseText(sync.path);
    }
  }

  /** Returns the path of the open file a model is of, and "" for any other model. */
  function findPath(model: monaco.editor.ITextModel) {
    // A model's own address spells its drive another way than its file's path does.
    const [path = ""] = [...openModels.value].find(([, open]) => open.model === model) ?? [];

    return path;
  }

  /**
   * Returns an open file's path and the version of its text once Go has all that was typed in its
   * model, and undefined for any other model.
   */
  async function settleModel(model: monaco.editor.ITextModel) {
    const sync = syncs.get(findPath(model));

    while (sync?.sending !== undefined) {
      await sync.sending;
    }

    const open = sync && openModels.value.get(sync.path);

    return sync !== undefined && open?.model === model
      ? { path: sync.path, version: open.textState.version }
      : undefined;
  }

  /**
   * Asks Go of a model's text once Go has all that was typed in it. A model that is no open
   * file's, as the side of a compare that shows a file on disk, has no answer.
   */
  async function askModel<Answer>(
    model: monaco.editor.ITextModel,
    makeOptions: (text: TextVersion) => UseQueryOptions<Answer>,
  ) {
    const text = await settleModel(model);

    return text && readQuery(makeOptions(text));
  }

  /** Asks Go, as askModel does, of a position of a model's text, as Monaco gives one. */
  function askAt<Answer>(
    model: monaco.editor.ITextModel,
    { lineNumber: line, column }: monaco.IPosition,
    makeOptions: (text: TextPosition) => UseQueryOptions<Answer>,
  ) {
    return askModel(model, (text) => makeOptions({ ...text, line, column }));
  }

  /** Asks Go, as askModel does, of the lines of a range of a model's text, as Monaco gives one. */
  function askLines<Answer>(
    model: monaco.editor.ITextModel,
    { startLineNumber: first, endLineNumber: last }: monaco.IRange,
    makeOptions: (text: TextLines) => UseQueryOptions<Answer>,
  ) {
    return askModel(model, (text) => makeOptions({ ...text, first, last }));
  }

  /** Returns an open file's path with the version its text is at now, and undefined for any other. */
  function findText(path: string): TextVersion | undefined {
    const version = openModels.value.get(path)?.textState.version;

    return version === undefined ? undefined : { path, version };
  }

  async function openText(sync: ModelSync) {
    try {
      const opened = await Service.OpenText(sync.path);

      sync.isOpen = true;

      const { text, lineEnding, encoding } = opened.text;
      const model = makeModel(sync, text, lineEnding, findLanguage(opened.format));

      // A file opens in its colors.
      await paintWhole(model, { path: sync.path, version: opened.version });
      if (syncs.get(sync.path) !== sync) {
        model.dispose();

        return;
      }

      setModel(sync, model, { textState: opened, encoding });
      applyWaitingChanges(sync);
    } catch (error) {
      openFailures.value.set(sync.path, formatError(error));
      triggerRef(openFailures);
    }
  }

  /**
   * Makes a model for a sync's path, which sends Go what is typed in it. Without a language Monaco
   * tells one by the path's ending.
   */
  function makeModel(
    sync: ModelSync,
    text: string,
    lineEnding: string,
    language: string | undefined,
  ) {
    const model = monaco.editor.createModel(text, language, monaco.Uri.file(sync.path));

    model.setEOL(
      lineEnding === "\r\n"
        ? monaco.editor.EndOfLineSequence.CRLF
        : monaco.editor.EndOfLineSequence.LF,
    );
    model.onDidChangeContent((contentChange) => {
      if (isApplying) {
        return;
      }

      sync.unsentEdits.push(contentChange.changes.map(({ range, text }) => ({ range, text })));
      void sendEdits(sync);
    });

    return model;
  }

  /** Has a model be the one of a sync's path, in place of the one that path has. */
  function setModel(
    sync: ModelSync,
    model: monaco.editor.ITextModel,
    open: Omit<OpenModel, "model">,
  ) {
    openModels.value.set(sync.path, { ...open, model });
    triggerRef(openModels);
  }

  /**
   * Sets Go's colors on a whole model, for its text at a version. Monaco asks for the colors of the
   * lines in view alone, a moment after they show, so a model painted whole shows and scrolls in
   * its colors.
   */
  async function paintWhole(model: monaco.editor.ITextModel, text: TextVersion) {
    if (!SCRIPT_LANGUAGE_IDS.includes(model.getLanguageId())) {
      return;
    }

    const typed = model.getVersionId();
    const numbers = await readQuery(tokensQuery({ ...text, first: 1, last: model.getLineCount() }));

    // What was typed while Go was asked has moved the words, and Monaco asks for those in view.
    if (numbers && model.getVersionId() === typed) {
      paintModel(model, numbers);
    }
  }

  async function repaintModel(model: monaco.editor.ITextModel) {
    const text = await settleModel(model);

    if (text !== undefined) {
      await paintWhole(model, text);
    }
  }

  /** Keeps how a text stands to its file, and its encoding where that is told with it. */
  function setTextState(
    sync: ModelSync,
    { version, isUnsaved, diskHash, isStale }: TextState,
    encoding?: Encoding,
  ) {
    const open = openModels.value.get(sync.path);
    if (open === undefined) {
      return;
    }

    openModels.value.set(sync.path, {
      model: open.model,
      textState: { version, isUnsaved, diskHash, isStale },
      encoding: encoding ?? open.encoding,
    });
    triggerRef(openModels);
  }

  /**
   * Sends what was typed, one change of the model at a time, each in the text of the version
   * before it. Where Go refuses one, the model takes Go's text, and the refusal is said.
   */
  async function sendEdits(sync: ModelSync) {
    if (sync.sending !== undefined) {
      return;
    }

    const { promise, resolve } = Promise.withResolvers<void>();

    sync.sending = promise;
    try {
      for (let edits = sync.unsentEdits.shift(); edits; edits = sync.unsentEdits.shift()) {
        const version = openModels.value.get(sync.path)?.textState.version ?? 0;

        setTextState(sync, await Service.EditText(sync.path, version, edits));
      }
    } catch (error) {
      sync.unsentEdits = [];
      await resetModel(sync);
      showError("What was typed could not be kept", error);
    } finally {
      sync.sending = undefined;
      applyWaitingChanges(sync);
      resolve();
    }
  }

  function applyWaitingChanges(sync: ModelSync) {
    for (const textChange of sync.waitingChanges.splice(0)) {
      applyChange(sync, textChange);
    }
  }

  /**
   * Takes what Go tells of a text: its edits where they are not this app window's own typing, and
   * how it stands to its file.
   */
  function applyChange(sync: ModelSync, textChange: TextChange) {
    const open = openModels.value.get(sync.path);
    if (open === undefined || textChange.version < open.textState.version) {
      return;
    }

    if (textChange.newPath !== "") {
      moveModel(sync, open, textChange);

      return;
    }
    if (textChange.version > open.textState.version + 1) {
      void resetModel(sync);

      return;
    }
    if (textChange.version > open.textState.version) {
      applyEdits(open.model, textChange.edits ?? []);
    }

    setTextState(sync, textChange, textChange.encoding);
  }

  /**
   * Gives a moved file's text a new model, with the same text: Monaco names a model by its path
   * for good. Go tells of the move before any tab can ask for the file at its new path.
   */
  function moveModel(sync: ModelSync, open: OpenModel, textChange: TextChange) {
    syncs.delete(sync.path);
    openModels.value.delete(sync.path);

    sync.path = textChange.newPath;
    syncs.set(sync.path, sync);
    const { model } = open;
    const moved = makeModel(sync, model.getValue(), model.getEOL(), model.getLanguageId());
    const { version, isUnsaved, diskHash, isStale, encoding } = textChange;

    setModel(sync, moved, { textState: { version, isUnsaved, diskHash, isStale }, encoding });
    void repaintModel(moved);
    // The editors that show the old model take the new one first.
    void nextTick(() => open.model.dispose());
  }

  /** Gives a model the text Go has, as one edit that undo takes back. */
  async function resetModel(sync: ModelSync) {
    const opened = await Service.OpenText(sync.path);
    await Service.CloseText(sync.path);

    const open = openModels.value.get(sync.path);
    if (open === undefined) {
      return;
    }

    applyEdits(open.model, [{ range: open.model.getFullModelRange(), text: opened.text.text }]);
    setTextState(sync, opened, opened.text.encoding);
  }

  function applyEdits(model: monaco.editor.ITextModel, edits: TextEdit[]) {
    isApplying = true;
    model.pushStackElement();
    model.pushEditOperations([], edits, () => null);
    model.pushStackElement();
    isApplying = false;
  }

  return {
    openModels,
    openFailures,
    openModel,
    closeModel,
    findPath,
    findText,
    settleModel,
    askModel,
    askAt,
    askLines,
    repaintModels,
  };
});
