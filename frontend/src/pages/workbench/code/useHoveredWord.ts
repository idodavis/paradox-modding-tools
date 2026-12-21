import { useTimeoutFn } from "@vueuse/core";
import * as monaco from "monaco-editor/editor/editor.api";
import { shallowRef, toValue, watch } from "vue";
import type { MaybeRefOrGetter } from "vue";

import { useSettings } from "@/app/useSettings";
import { caretQuery } from "@/queries/editor";
import { useModelsStore } from "@/stores/models";
import { SettingKey } from "@services/app";

import type { FilePosition } from "./useCaret";

/**
 * How long the pointer rests on a word before its hover card shows, and how long it is off the
 * word and the card before the card goes, in milliseconds.
 */
const HOVER_DELAY = 300;

/** The word a hover card shows for. */
export interface HoveredWord {
  /** Where the pointer came to rest in the word. */
  position: FilePosition;
  /** Where the word stands in its file, and on the screen. */
  range: monaco.IRange;
  bounds: DOMRect;
}

/**
 * Returns the word of an editor that the pointer rests on, once Go has something to say of it or
 * a finding stands there. The word stays while the pointer is on it or on its hover card, which
 * holdCard is told of, and goes at once on a click, a key, a scroll or dismiss.
 * @param hasFinding Whether a finding stands at a range of the editor's file.
 */
export function useHoveredWord(
  editor: MaybeRefOrGetter<monaco.editor.ICodeEditor | undefined>,
  hasFinding: (range: monaco.IRange) => boolean,
) {
  const modelsStore = useModelsStore();
  const { readSetting } = useSettings();

  const hoveredWord = shallowRef<HoveredWord>();
  // Where the pointer is in the text, as Monaco told of it last.
  let pointed: monaco.Position | undefined;
  let isOverCard = false;

  const showing = useTimeoutFn(() => void show(), HOVER_DELAY, { immediate: false });
  const leaving = useTimeoutFn(
    () => {
      if (!isOverCard) {
        hoveredWord.value = undefined;
      }
    },
    HOVER_DELAY,
    { immediate: false },
  );

  // Shows the word at the pointer, where the pointer has not moved since Go was asked of it.
  async function show() {
    const shown = toValue(editor);
    const model = shown?.getModel();
    const position = pointed;
    if (!shown || !model || position === undefined) {
      return;
    }

    const { lineNumber: line, column } = position;
    const caret = await modelsStore.askModel(model, (text) =>
      caretQuery({ ...text, line, column }),
    );
    const range = caret?.word ? caret.range : monaco.Range.fromPositions(position);
    if (pointed !== position || isOverCard || (!caret?.hoverCard && !hasFinding(range))) {
      return;
    }

    const start = shown.getScrolledVisiblePosition(monaco.Range.getStartPosition(range));
    const end = shown.getScrolledVisiblePosition(monaco.Range.getEndPosition(range));
    const box = shown.getDomNode()?.getBoundingClientRect();
    if (!start || !end || !box) {
      return;
    }

    leaving.stop();
    hoveredWord.value = {
      position: { path: modelsStore.findPath(model), line, column },
      range,
      bounds: new DOMRect(
        box.left + start.left,
        box.top + start.top,
        Math.max(end.left - start.left, 1),
        start.height,
      ),
    };
  }

  function dismiss() {
    showing.stop();
    leaving.stop();
    pointed = undefined;
    isOverCard = false;
    hoveredWord.value = undefined;
  }

  /** Keeps the word while the pointer is over its hover card, and lets it go a moment after. */
  function holdCard(isOver: boolean) {
    isOverCard = isOver;
    if (!isOver) {
      leaving.start();
    }
  }

  function followPointer({ target }: monaco.editor.IEditorMouseEvent) {
    const position =
      target.type === monaco.editor.MouseTargetType.CONTENT_TEXT ? target.position : undefined;
    const shown = hoveredWord.value;
    if (position && shown && monaco.Range.containsPosition(shown.range, position)) {
      leaving.stop();

      return;
    }

    pointed = position;
    leaving.start();
    if (position && readSetting(SettingKey.HoverCardsSetting, true)) {
      showing.start();
    } else {
      showing.stop();
    }
  }

  function leaveEditor() {
    pointed = undefined;
    showing.stop();
    leaving.start();
  }

  watch(
    () => toValue(editor),
    (created, _left, onCleanup) => {
      const listened = [
        created?.onMouseMove(followPointer),
        created?.onMouseLeave(leaveEditor),
        created?.onMouseDown(dismiss),
        created?.onKeyDown(dismiss),
        created?.onDidScrollChange(dismiss),
        created?.onDidChangeModel(dismiss),
      ];

      onCleanup(() => listened.forEach((made) => made?.dispose()));
    },
    { immediate: true },
  );

  return { hoveredWord, holdCard, dismiss };
}
