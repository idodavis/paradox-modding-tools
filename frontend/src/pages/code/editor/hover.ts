/** The hover card over an editor, in place of Monaco's own. It shows above the word so the lines below stay free. */
import { useDebounceFn } from "@vueuse/core";
import * as monaco from "monaco-editor/editor/editor.api";
import { shallowRef, type ShallowRef } from "vue";

import type { Diagnostic } from "@internal/engine/jomini/models";
import type { HoverCard } from "@services/editor/models";
import * as editorApi from "@services/editor/service";
import type { editor } from "monaco-editor";
import { useSettingsStore } from "@/stores/settings";
import { ask, type Model } from "./models";

/** A Hover is what is on show: the word's hover card if it has one, its diagnostics, and its box on the page. */
interface Hover {
  hoverCard: HoverCard | null;
  diagnostics: Diagnostic[];
  anchor: DOMRect;
}

/**
 * attachHover shows a hover card over the word the pointer rests on in an editor, with the model's diagnostics on the
 * word. It returns the card on show and functions to close it, hold it open and detach from the editor.
 */
export function attachHover(
  codeEditor: editor.IStandaloneCodeEditor,
  model: Model,
): {
  hover: ShallowRef<Hover | null>;
  close: () => void;
  hold: (isOverCard: boolean) => void;
  detach: () => void;
} {
  const settings = useSettingsStore();
  const { card: hover, close: closeCard, closeLater, keep, hold, isHeld } = useHeldCard<Hover>();
  // Where the pointer rests, and the range the card on show covers.
  let target: monaco.IPosition | null = null;
  let shown: monaco.IRange | null = null;

  /** close takes the card down at once. */
  const close = (): void => {
    closeCard();
    target = null;
    shown = null;
  };

  /** findCard shows the hover card and diagnostics at the pointer. It shows nothing if the pointer has moved on. */
  const findCard = useDebounceFn(
    async (word: editor.IWordAtPosition, pointer: monaco.IPosition) => {
      const hoverCard = await ask(model.model, () =>
        editorApi.Hover(model.place.path, pointer.lineNumber, pointer.column),
      );
      if (isHeld() || target?.lineNumber !== pointer.lineNumber || target.column !== pointer.column)
        return;
      const { lineNumber } = pointer;
      const span =
        hoverCard?.range ??
        new monaco.Range(lineNumber, word.startColumn, lineNumber, word.endColumn);
      shown = span;
      const diagnostics = model.diagnostics.filter(({ range }) =>
        monaco.Range.areIntersectingOrTouching(range, span),
      );
      const start = codeEditor.getScrolledVisiblePosition({
        lineNumber: span.startLineNumber,
        column: span.startColumn,
      });
      const end = codeEditor.getScrolledVisiblePosition({
        lineNumber: span.endLineNumber,
        column: span.endColumn,
      });
      const box = codeEditor.getDomNode()?.getBoundingClientRect();
      if ((!hoverCard && !diagnostics.length) || !start || !end || !box) return;
      const width = Math.max(end.left - start.left, 1);
      hover.value = {
        hoverCard,
        diagnostics,
        anchor: new DOMRect(box.left + start.left, box.top + start.top, width, start.height),
      };
    },
    300,
  );

  const subscriptions = [
    codeEditor.onMouseMove((event) => {
      const position =
        event.target.type === monaco.editor.MouseTargetType.CONTENT_TEXT
          ? event.target.position
          : null;
      const word = position && codeEditor.getModel()?.getWordAtPosition(position);
      if (
        position &&
        word &&
        hover.value &&
        shown &&
        monaco.Range.containsPosition(shown, position)
      ) {
        keep();

        return;
      }

      target = position && word ? position : null;
      shown = null;
      closeLater();
      if (position && word && settings.isOn("code.hover")) void findCard(word, position);
    }),
    codeEditor.onMouseDown(close),
    codeEditor.onContextMenu(close),
    codeEditor.onKeyDown(close),
    codeEditor.onDidScrollChange(close),
    codeEditor.onMouseLeave(closeLater),
  ];

  return {
    hover,
    close,
    hold,
    detach: () => {
      subscriptions.forEach((subscription) => subscription.dispose());
      close();
    },
  };
}

/** useHeldCard keeps a card up while the pointer is on it. It returns the card on show and its controls. */
function useHeldCard<T>(): {
  card: ShallowRef<T | null>;
  close: () => void;
  closeLater: () => void;
  keep: () => void;
  hold: (isOverCard: boolean) => void;
  isHeld: () => boolean;
} {
  const card = shallowRef<T | null>(null);
  let onCard = false;
  let timer: ReturnType<typeof setTimeout> | undefined;
  /** close takes the card down at once. */
  const close = (): void => {
    clearTimeout(timer);
    onCard = false;
    card.value = null;
  };

  /** closeLater takes the card down after a moment, unless the pointer is on it by then. */
  const closeLater = (): void => {
    clearTimeout(timer);
    timer = setTimeout(() => onCard || (card.value = null), 300);
  };

  /** hold records whether the pointer is on the card. Once it leaves, the card goes after a moment. */
  const hold = (isOverCard: boolean): void => {
    onCard = isOverCard;
    if (!isOverCard) closeLater();
  };

  return { card, close, closeLater, keep: () => clearTimeout(timer), hold, isHeld: () => onCard };
}
