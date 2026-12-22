import { useTimeoutFn } from "@vueuse/core";
import * as monaco from "monaco-editor/editor/editor.api";
import { shallowRef, toValue, watch } from "vue";
import type { MaybeRefOrGetter } from "vue";

import { useSettings } from "@/app/useSettings";
import { caretQuery } from "@/queries/editor";
import { useModelsStore } from "@/stores/models";
import type { Caret } from "@internal/loadorder";
import { SettingKey } from "@services/app";

/**
 * The acts that go to a word's sites, by Monaco's actions and PMT's own, each with its shortcut
 * and the word the hover card says it by. One the card does not show has no word.
 */
export const SITE_ACTIONS = [
  {
    label: "Go to definition",
    action: "editor.action.revealDefinition",
    shortcut: "f12",
    cardWord: "definition",
    takesImage: true,
  },
  {
    label: "Peek definition",
    action: "editor.action.peekDefinition",
    shortcut: "alt_f12",
    cardWord: "peek",
    takesImage: true,
  },
  {
    label: "Peek references",
    // Monaco's "go to references" jumps to a lone reference and shows no peek.
    action: "editor.action.referenceSearch.trigger",
    shortcut: "shift_f12",
    cardWord: "references",
    takesImage: false,
  },
  {
    label: "Find all references",
    action: "pmt.findAllReferences",
    shortcut: "shift_alt_f12",
    cardWord: "",
    takesImage: false,
  },
];

/**
 * How long the pointer rests on a word before Go is asked of it, in milliseconds. Go answers in
 * about a millisecond, so this is what the hover card waits for.
 */
const REST_DELAY = 100;

/** How long the pointer is off the word and its hover card before it goes, in milliseconds. */
const LEAVE_DELAY = 300;

/** The word a hover card shows for. */
export interface HoveredWord {
  /** What Go says of the word. */
  caret: Caret;
  /** Where the word stands in its file, and on the screen. */
  range: monaco.IRange;
  bounds: DOMRect;
}

/**
 * Returns the word of an editor that the pointer rests on, once Go has something to say of it or
 * a finding stands there. The word stays while the pointer is on it or on its hover card, which
 * holdHoverCard is told of, and goes at once on a click, a key, a scroll or dismiss.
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
  let isOverHoverCard = false;

  const showing = useTimeoutFn(() => void show(), REST_DELAY, { immediate: false });
  const leaving = useTimeoutFn(
    () => {
      if (!isOverHoverCard) {
        hoveredWord.value = undefined;
      }
    },
    LEAVE_DELAY,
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

    const caret = await modelsStore.askAt(model, position, caretQuery);
    const range = caret?.word ? caret.range : monaco.Range.fromPositions(position);
    if (!caret || pointed !== position || isOverHoverCard) {
      return;
    }
    if (!caret.hoverCard && !hasFinding(range)) {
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
      caret,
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
    isOverHoverCard = false;
    hoveredWord.value = undefined;
  }

  /** Keeps the word while the pointer is over its hover card, and lets it go a moment after. */
  function holdHoverCard(isOver: boolean) {
    isOverHoverCard = isOver;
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
    if (position && readSetting(SettingKey.HoverCardsSetting)) {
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

  return { hoveredWord, holdHoverCard, dismiss };
}
