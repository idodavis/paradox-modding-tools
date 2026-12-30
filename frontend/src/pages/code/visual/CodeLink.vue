<script setup lang="ts">
import { refDebounced } from "@vueuse/core";
import { editor as monacoEditor, Range } from "monaco-editor/editor/editor.api";
import type { IPosition, IRange } from "monaco-editor";
import { computed, watch, watchEffect } from "vue";

import type { Model } from "@/pages/code/editor/models";
import { useVisualStore } from "@/stores/visual";
import type { Coat } from "@services/visual/models";

const {
  model,
  codeEditor = undefined,
  coat,
  boxes,
} = defineProps<{
  model: Model;
  /** The editor that shows the model, once it is created. */
  codeEditor?: monacoEditor.IStandaloneCodeEditor;
  coat: Coat;
  /** The box each layer covers in the picture. */
  boxes: Map<number, DOMRect>;
}>();

const visualStore = useVisualStore();
const file = computed(() => visualStore.file(model.place.path));

/** The layers this file writes. A coat's layers can come from its parent coat in another file. */
const ownLayers = computed(() =>
  (coat.layers ?? [])
    .map(({ place, range }, position) => ({ position, place, range }))
    .filter(({ place }) => place.foldedPath === model.place.foldedPath),
);
// One eye hides every layer whose block starts on its line.
const firstLines = computed(() =>
  Map.groupBy(ownLayers.value, ({ range }) => range.startLineNumber),
);
const selectedLayer = computed(() =>
  ownLayers.value.find(({ position }) => position === file.value.selected),
);

const marks = computed<monacoEditor.IModelDeltaDecoration[]>(() => [
  ...markBlock(selectedLayer.value?.range, { isWholeLine: true, className: "pmt-selected-layer" }),
  ...ownLayers.value
    .filter(({ position }) => file.value.hidden.includes(position))
    .flatMap(({ range }) => markBlock(range, { inlineClassName: "pmt-hidden-layer" })),
  ...[...firstLines.value].flatMap(([line, layers]) => {
    const isOff = layers.every(({ position }) => file.value.hidden.includes(position));
    const eye = isOff ? "codicon codicon-eye-closed pmt-eye-off" : "codicon codicon-eye pmt-eye";

    return [
      { range: new Range(line, 1, line, 1), options: { glyphMarginClassName: eye } },
      ...markSize(line, boxes.get(layers[0].position)),
    ];
  }),
]);
const hoverMarks = computed(() => {
  const { selected, hovered } = file.value;
  const layer =
    hovered === selected ? undefined : ownLayers.value.find(({ position }) => position === hovered);

  return markBlock(layer?.range, { isWholeLine: true, className: "pmt-hovered-layer" });
});

function markBlock(
  range: IRange | undefined,
  options: monacoEditor.IModelDecorationOptions,
): monacoEditor.IModelDeltaDecoration[] {
  return range
    ? [{ range: new Range(range.startLineNumber, 1, range.endLineNumber, 1), options }]
    : [];
}

/** Returns the badge after a line that says the size its layer is drawn at. */
function markSize(line: number, box: DOMRect | undefined): monacoEditor.IModelDeltaDecoration[] {
  if (!box) return [];

  const end = model.model.getLineMaxColumn(line);

  return [
    {
      range: new Range(line, end, line, end),
      options: {
        showIfCollapsed: true,
        after: {
          content: `${Math.round(box.width)} × ${Math.round(box.height)}`,
          inlineClassName: box.width && box.height ? "pmt-size" : "pmt-size pmt-size-empty",
        },
      },
    },
  ];
}

function findLayer(position: IPosition | null): number | undefined {
  return position
    ? ownLayers.value.findLast(({ range }) => Range.containsPosition(range, position))?.position
    : undefined;
}

/** Returns the layers whose eye the pointer is on. */
function listEyed({ type, position }: monacoEditor.IMouseTarget) {
  const isEye = type === monacoEditor.MouseTargetType.GUTTER_GLYPH_MARGIN;

  return (isEye && firstLines.value.get(position?.lineNumber ?? 0)) || [];
}

watch(
  () => codeEditor,
  (editor, _previous, onCleanup) => {
    if (!editor) return;

    editor.updateOptions({ glyphMargin: true });
    const markCollection = editor.createDecorationsCollection();
    const hoverCollection = editor.createDecorationsCollection();
    const stop = watchEffect(() => {
      markCollection.set(marks.value);
      hoverCollection.set(hoverMarks.value);
    });
    const subscriptions = [
      editor.onMouseMove(({ target }) => {
        const [eyed] = listEyed(target);
        visualStore.hover(model.place.path, eyed?.position ?? findLayer(target.position) ?? null);
      }),
      editor.onMouseLeave(() => visualStore.hover(model.place.path, null)),
      editor.onMouseDown(({ target }) => {
        const eyed = listEyed(target);
        const isOff = eyed.every(({ position }) => file.value.hidden.includes(position));
        for (const { position } of eyed) visualStore.hide(model.place.path, position, !isOff);
      }),
    ];
    onCleanup(() => {
      stop();
      subscriptions.forEach((subscription) => subscription.dispose());
      visualStore.hover(model.place.path, null);
      if (!editor.getModel()) return;

      markCollection.clear();
      hoverCollection.clear();
      editor.updateOptions({ glyphMargin: false });
    });
  },
  { immediate: true },
);

watch(selectedLayer, (layer) => {
  const position = codeEditor?.getPosition();
  if (layer && !(position && Range.containsPosition(layer.range, position))) {
    codeEditor?.revealLineInCenterIfOutsideViewport(layer.range.startLineNumber);
  }
});

const caret = refDebounced(
  computed(() => ({ lineNumber: model.caret.line, column: model.caret.column })),
  300,
);
// A new coat selects too, since the caret that drew it is already in one of its layers.
watch([caret, () => coat.key], () => {
  const layer = findLayer(caret.value);
  if (layer !== undefined && layer !== file.value.selected)
    visualStore.select(model.place.path, layer);
});
</script>

<template>
  <span hidden />
</template>
