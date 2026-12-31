<script setup lang="ts">
import type { SplitterItem } from "@nuxt/ui";
import { useMutation, useQuery } from "@pinia/colada";
import { refDebounced, useEventListener, useLocalStorage } from "@vueuse/core";
import { Range } from "monaco-editor/editor/editor.api";
import type { IPosition } from "monaco-editor";
import { storeToRefs } from "pinia";
import {
  computed,
  nextTick,
  shallowRef,
  useTemplateRef,
  watch,
  watchEffect,
  watchPostEffect,
} from "vue";

import { findCommand, findKbds } from "@/app/commands";
import ChoiceGallery from "@/components/ChoiceGallery.vue";
import PictureViewport, { DRAG } from "@/components/PictureViewport.vue";
import { fileUrl } from "@/lib/file";
import { describeError } from "@/lib/format";
import CodeEditor from "@/pages/code/CodeEditor.vue";
import { applyEdits, fetchEdits, flushTexts, type Model } from "@/pages/code/editor/models";
import { coatQuery, coatsQuery, framesQuery } from "@/queries/visual";
import { useVisualStore } from "@/stores/visual";
import { useWorkspaceStore, VANILLA } from "@/stores/workspace";
import type { Instance, ListedCoat } from "@services/visual/models";
import * as visual from "@services/visual/service";
import type { Edit } from "@services/workspace/models";

import { drawCoat, findBoxes, isOwn } from "./coat";
import CoatDetail from "./CoatDetail.vue";
import CoatTile from "./CoatTile.vue";
import CodeLink from "./CodeLink.vue";
import LayerMarks from "./LayerMarks.vue";

const { model, active, toolbar } = defineProps<{
  model: Model;
  active: boolean;
  /** The bar the view's buttons are shown in, null until the page has drawn it. */
  toolbar: HTMLElement | null;
}>();

/** An instance being dragged. A dropped one is kept until the coat is drawn with its new position. */
interface Drag {
  layer: number;
  position: number;
  instance: Instance;
  key: string;
  start: DOMPoint;
  offset: DOMPoint;
  isDropped: boolean;
}

/** The longer side a coat is drawn at, in pixels. */
const COAT_SIZE = 1080;
// An emblem is placed by its position and a sub by its offset.
const POSITION_KEYS = ["position", "offset"];
// The code and the panel close when dragged past their least size.
const PANES: SplitterItem[] = [
  { id: "code", slot: "code", defaultSize: 35, minSize: 15, collapsible: true, collapsedSize: 0 },
  { id: "picture", slot: "picture", defaultSize: 40, minSize: 20 },
  { id: "panel", slot: "panel", defaultSize: 25, minSize: 15, collapsible: true, collapsedSize: 0 },
];
const SAVE = findCommand("editor.save");

const visualStore = useVisualStore();
const workspaceStore = useWorkspaceStore();
const { isCodeOpen, isPanelOpen } = storeToRefs(visualStore);
const PANE_BUTTONS = [
  {
    pane: "code",
    icon: "i-lucide-panel-left",
    tooltip: "The code beside the picture",
    isOpen: isCodeOpen,
  },
  { pane: "panel", icon: "i-lucide-panel-right", tooltip: "The panel", isOpen: isPanelOpen },
];

const splitter = useTemplateRef("splitter");
const code = useTemplateRef("code");
const viewport = useTemplateRef("viewport");
const canvas = useTemplateRef<HTMLCanvasElement>("canvas");
const hasGrid = useLocalStorage("pmt.visual.grid", false);
const file = computed(() => visualStore.file(model.place.path));

const { data: coats } = useQuery(() => ({
  ...coatsQuery(model.place.path),
  enabled: workspaceStore.isOpen(),
}));
// The caret settles before its coat is drawn, so moving through the file does not draw each coat passed.
const caret = refDebounced(
  computed(() => ({ lineNumber: model.caret.line, column: model.caret.column })),
  300,
);
const coatKey = computed(() => {
  const listed = coats.value ?? [];
  const shown = listed.find(({ key }) => key === file.value.coat);

  return (shown ?? findCoat(caret.value) ?? listed[0])?.key ?? "";
});
/** The file's coats for the gallery. Of a key written twice it has the last, which is the one drawn. */
const coatChoices = computed(() => [
  ...new Map(
    (coats.value ?? []).map(({ key, title }) => [
      key,
      { value: key, label: title || key, detail: title && key },
    ]),
  ).values(),
]);
watchEffect(() => {
  if (coatKey.value) visualStore.showCoat(model.place.path, coatKey.value);
});
// Only a caret that enters another coat draws it, so a coat picked in the list stays drawn.
const caretCoat = computed(() => findCoat(caret.value)?.key);
watch(caretCoat, (key) => key && visualStore.showCoat(model.place.path, key));
watch(coatKey, () => viewport.value?.fit());

const {
  data: coat,
  error,
  asyncStatus,
  refetch,
} = useQuery(() => ({
  ...coatQuery({ path: model.place.path, key: coatKey.value, picks: visualStore.picks }),
  enabled: !!coatKey.value,
}));
const drag = shallowRef<Drag | null>(null);
/** The version of the model's text that the coat's places are in. */
const coatVersion = shallowRef(-1);
watch(
  coat,
  () => {
    coatVersion.value = model.sentVersion;
    drag.value = null;
  },
  { immediate: true },
);
const boxes = computed(() =>
  coat.value ? moveBox(findBoxes(coat.value, COAT_SIZE)) : new Map<number, DOMRect[]>(),
);
/** The box of each layer: its selected or hovered instance's, else its first. */
const layerBoxes = computed(() => {
  const { selected, instance, hovered, hoveredInstance } = file.value;

  return new Map(
    [...boxes.value].map(([layer, instances]) => {
      const position =
        (layer === selected ? instance : null) ?? (layer === hovered ? hoveredInstance : null);

      return [layer, instances[position ?? 0] ?? instances[0]];
    }),
  );
});
const hiddenLayers = computed(() =>
  file.value.hidden.map((layer) => ({
    layer,
    texture: coat.value?.layers?.[layer]?.texture ?? "",
  })),
);

const { data: frames } = useQuery(() => ({ ...framesQuery, enabled: workspaceStore.isOpen() }));
// The "Field" option, which no frame is called, draws the coat unframed.
const frameOptions = computed(() => [
  { label: "Field", value: "Field" },
  ...(frames.value ?? []).map(({ label, place }) => ({
    label:
      place.origin === VANILLA ? label : `${label} · ${workspaceStore.originName(place.origin)}`,
    value: label,
  })),
]);
const framePlace = computed(
  () => frames.value?.find(({ label }) => label === visualStore.frame)?.place,
);
const frameMask = computed(() =>
  framePlace.value
    ? { maskImage: `url("${fileUrl(framePlace.value.path)}")`, maskSize: "100% 100%" }
    : {},
);

const { mutate: edit } = useMutation({
  mutation: async (question: () => Promise<Edit[] | null>) => {
    // A coat being read again may have the places of an older text.
    const version = asyncStatus.value === "loading" ? -1 : coatVersion.value;
    applyEdits(model, await fetchEdits(model, version, question));
    // Once Go has the new text the coat is drawn anew, and until then the next edit is refused.
    await flushTexts();
  },
  onError: () => (drag.value = null),
});

const renderedMs = shallowRef(0);
watchPostEffect(() => {
  if (!canvas.value || !coat.value) return;

  const layers =
    coat.value.layers?.filter((_, layer) => !file.value.hidden.includes(layer)) ?? null;
  const started = performance.now();
  void drawCoat(canvas.value, { ...coat.value, layers }, COAT_SIZE).then(() => {
    renderedMs.value = Math.round(performance.now() - started);
  });
});

// The viewport's pane takes the pointer and the keys, so a click off the picture selects nothing.
const pane = computed(() => viewport.value?.pane);
useEventListener(pane, "click", applyClick);
useEventListener(pane, "keydown", applyKey);
useEventListener(pane, "pointermove", applyPointer);
useEventListener(pane, "pointerleave", () => visualStore.hover(model.place.path, null));
useEventListener(canvas, "pointerdown", startDrag);
useEventListener(canvas, "pointermove", moveDrag);
useEventListener(canvas, "pointerup", dropDrag);
useEventListener(canvas, "pointercancel", () => (drag.value = null));

// The splitter must have laid its panes out before the code and the panel can open or close.
watch([isCodeOpen, isPanelOpen, splitter], () =>
  nextTick(() => {
    for (const button of PANE_BUTTONS) {
      const panel = splitter.value?.panelsRef[PANES.findIndex(({ id }) => id === button.pane)];
      if (button.isOpen.value) panel?.expand();
      else panel?.collapse();
    }
  }),
);
watch(
  () => file.value.selected,
  async (layer) => {
    await nextTick();
    const box = layerBoxes.value.get(layer ?? -1);
    if (box) viewport.value?.reveal(box);
  },
);

function findCoat(position: IPosition): ListedCoat | undefined {
  return coats.value?.findLast(({ range }) => Range.containsPosition(range, position));
}

/** Returns how much the viewport scales the picture. */
function findScale(): number {
  const element = canvas.value;

  return element?.offsetWidth ? element.getBoundingClientRect().width / element.offsetWidth : 1;
}

/** Returns where a mouse event is on the picture, in its pixels. */
function findPoint(event: MouseEvent): DOMPoint {
  const { left, top } = canvas.value?.getBoundingClientRect() ?? new DOMRect();
  const scale = findScale();

  return new DOMPoint((event.clientX - left) / scale, (event.clientY - top) / scale);
}

function contains(box: DOMRect, point: DOMPoint): boolean {
  return point.x >= box.left && point.x <= box.right && point.y >= box.top && point.y <= box.bottom;
}

/** Returns the layers under the pointer, the one with the smallest box first. */
function listHits(event: MouseEvent): number[] {
  const point = findPoint(event);

  return [...boxes.value]
    .filter(([, instances]) => instances.some((box) => contains(box, point)))
    .map(([layer, instances]) => ({
      layer,
      area: Math.min(...instances.map((box) => box.width * box.height)),
    }))
    .toSorted((first, second) => first.area - second.area)
    .map(({ layer }) => layer);
}

/** Returns the layer a click selects, so that repeated clicks on one spot reach every layer there. */
function findTarget(hits: number[]): number | null {
  return hits.length ? hits[(hits.indexOf(file.value.selected ?? -1) + 1) % hits.length] : null;
}

/** Returns the position of a layer's instance under the pointer. */
function findInstance(layer: number | null, event: MouseEvent): number | null {
  const point = findPoint(event);
  const position = boxes.value.get(layer ?? -1)?.findIndex((box) => contains(box, point)) ?? -1;

  return position < 0 ? null : position;
}

/** Selects what is clicked, or nothing for a click off the picture. A selected layer opens the panel. */
function applyClick(event: MouseEvent): void {
  if (event.currentTarget instanceof HTMLElement)
    event.currentTarget.focus({ preventScroll: true });
  // The click that ends a drag selects nothing more.
  if (drag.value) return;

  const target = findTarget(listHits(event));
  visualStore.select(model.place.path, target, findInstance(target, event));
  if (target !== null) isPanelOpen.value = true;
}

/** Hovers what a click at the pointer would select. */
function applyPointer(event: PointerEvent): void {
  const target = findTarget(listHits(event));
  visualStore.hover(model.place.path, target, findInstance(target, event));
}

/** Clears the selection on Escape and shows the hidden layers on Shift+H. */
function applyKey(event: KeyboardEvent): void {
  if (event.ctrlKey || event.altKey || event.metaKey) return;

  if (event.key === "Escape") visualStore.select(model.place.path, null);
  else if (event.key === "H") file.value.hidden = [];
  else return;

  event.preventDefault();
}

/** Starts dragging the instance under a press, if this file writes it. An instance no block writes stays put. */
function startDrag(event: PointerEvent): void {
  const hits = listHits(event);
  const target = hits.find((layer) => layer === file.value.selected) ?? findTarget(hits);
  const position = findInstance(target, event);
  const layer = coat.value?.layers?.[target ?? -1];
  const instance = layer?.instances?.[position ?? -1];
  const key = POSITION_KEYS.find((name) => layer?.inputs?.[name]);
  if (
    event.button !== 0 ||
    target === null ||
    position === null ||
    !coat.value ||
    !layer ||
    !instance ||
    !key
  )
    return;
  if (!instance.range.startLineNumber || !isOwn(coat.value, layer, model.place)) return;

  event.stopPropagation();
  canvas.value?.setPointerCapture(event.pointerId);
  const start = findPoint(event);
  drag.value = {
    layer: target,
    position,
    instance,
    key,
    start,
    offset: new DOMPoint(),
    isDropped: false,
  };
}

function moveDrag(event: PointerEvent): void {
  const moving = drag.value;
  if (!moving || moving.isDropped) return;

  const point = findPoint(event);
  drag.value = {
    ...moving,
    offset: new DOMPoint(point.x - moving.start.x, point.y - moving.start.y),
  };
  if (isDragged(drag.value)) visualStore.select(model.place.path, moving.layer, moving.position);
}

/** Ends a press on the coat. A drag writes the instance's new position as one edit. */
function dropDrag(): void {
  const moving = drag.value;
  if (!moving || moving.isDropped) return;

  if (!isDragged(moving) || !canvas.value) {
    drag.value = null;

    return;
  }

  drag.value = { ...moving, isDropped: true };
  const [across, down] = moving.instance.position;
  const place = [
    across + moving.offset.x / canvas.value.width,
    down + moving.offset.y / canvas.value.height,
  ];
  const value = `{ ${place.map((part) => Number(part.toFixed(3))).join(" ")} }`;
  const block = moving.instance.range;
  edit(() => visual.EditProperties(model.place.path, [{ block, key: moving.key, value }]));
}

/** Reports whether a press has moved far enough to be a drag. */
function isDragged(moving: Drag): boolean {
  return Math.hypot(moving.offset.x, moving.offset.y) * findScale() >= DRAG;
}

/** Moves the box of the dragged instance, so that its mark follows the pointer. */
function moveBox(found: Map<number, DOMRect[]>): Map<number, DOMRect[]> {
  const moving = drag.value;
  const instances = found.get(moving?.layer ?? -1);
  const box = instances?.[moving?.position ?? -1];
  if (moving && instances && box) {
    instances[moving.position] = new DOMRect(
      box.x + moving.offset.x,
      box.y + moving.offset.y,
      box.width,
      box.height,
    );
  }

  return found;
}

/** Returns a PNG of the coat as drawn, cut to the picked frame. */
async function snapshotCoat(): Promise<Blob | null> {
  const source = canvas.value;
  const sheet = document.createElement("canvas");
  const drawing = sheet.getContext("2d");
  if (!source || !drawing) return null;

  Object.assign(sheet, { width: source.width, height: source.height });
  drawing.drawImage(source, 0, 0);
  if (framePlace.value) {
    const frame = new Image();
    frame.src = fileUrl(framePlace.value.path);
    await frame.decode();
    drawing.globalCompositeOperation = "destination-in";
    drawing.drawImage(frame, 0, 0, sheet.width, sheet.height);
  }

  return new Promise((resolve) => sheet.toBlob(resolve, "image/png"));
}

function openCode(): void {
  const listed = coats.value?.find(({ key }) => key === coatKey.value);
  if (listed) visualStore.showCode(model.place, listed.range);
}

/** Keeps a pane's button in step with its size. The first size is the splitter's saved one, which opens nothing. */
function followPane(index: number, size: number, previous: number | undefined): void {
  const button = PANE_BUTTONS.find(({ pane }) => pane === PANES[index]?.id);
  if (button && previous !== undefined) button.isOpen.value = size > 0;
}
</script>

<template>
  <div class="flex min-h-0 min-w-0 flex-1">
    <Teleport v-if="toolbar" :to="toolbar">
      <UTooltip text="Save" :kbds="findKbds('editor.save')">
        <UButton
          label="Save picture"
          icon="i-lucide-save"
          size="xs"
          :disabled="!model.unsaved"
          @click="SAVE?.onSelect?.($event)"
        />
      </UTooltip>
      <USelect
        v-if="frameOptions.length > 1"
        v-model="visualStore.frame"
        placeholder="Field"
        :items="frameOptions"
        icon="i-lucide-shield"
        size="xs"
        class="w-36 shrink-0"
      />
      <UTooltip text="Draw a grid over the picture">
        <UButton
          icon="i-lucide-grid-3x3"
          square
          size="xs"
          :color="hasGrid ? 'primary' : 'neutral'"
          :variant="hasGrid ? 'soft' : 'ghost'"
          aria-label="Grid"
          :aria-pressed="hasGrid"
          @click="hasGrid = !hasGrid"
        />
      </UTooltip>
      <UTooltip v-for="button in PANE_BUTTONS" :key="button.pane" :text="button.tooltip">
        <UButton
          :icon="button.icon"
          square
          size="xs"
          :color="button.isOpen.value ? 'primary' : 'neutral'"
          :variant="button.isOpen.value ? 'soft' : 'ghost'"
          :aria-label="button.tooltip"
          :aria-pressed="button.isOpen.value"
          @click="button.isOpen.value = !button.isOpen.value"
        />
      </UTooltip>
    </Teleport>
    <USplitter
      ref="splitter"
      :items="PANES"
      auto-save-id="pmt.visual.panes"
      class="min-h-0 min-w-0 flex-1"
      @resize="followPane"
    >
      <template #code="{ collapsed }">
        <CodeEditor v-if="!collapsed" ref="code" :model="model" :active="active" />
      </template>
      <template #picture>
        <div class="relative flex h-full min-h-0 min-w-0 flex-1 flex-col">
          <PictureViewport ref="viewport" :snapshot="snapshotCoat" :title="coatKey">
            <div class="relative">
              <canvas ref="canvas" class="block" :style="frameMask" />
              <div v-if="hasGrid" class="pmt-grid pointer-events-none absolute inset-0" />
              <LayerMarks :boxes="layerBoxes" :selected="file.selected" :hovered="file.hovered" />
            </div>
            <template #toolbar>
              <span v-if="asyncStatus === 'loading'" class="flex items-center gap-1.5 px-1">
                <UIcon name="i-lucide-loader-circle" class="size-3.5 animate-spin" />Drawing
              </span>
              <span v-else-if="coat" class="flex items-center gap-1.5 px-1">
                <UIcon name="i-lucide-circle-check" class="size-3.5 text-success" />Rendered in
                {{ renderedMs }} ms
              </span>
              <UPopover v-if="hiddenLayers.length" :content="{ side: 'top', align: 'start' }">
                <UButton
                  :label="`${hiddenLayers.length} hidden`"
                  icon="i-lucide-eye-off"
                  trailing-icon="i-lucide-chevron-up"
                  color="neutral"
                  variant="ghost"
                  size="xs"
                />
                <template #content>
                  <ul class="flex max-h-80 w-100 flex-col overflow-auto p-1 text-12">
                    <li
                      v-for="{ layer, texture } in hiddenLayers"
                      :key="layer"
                      class="flex items-center rounded hover:bg-accented"
                    >
                      <button
                        type="button"
                        class="min-w-0 grow truncate px-1.5 py-1 text-start font-mono text-toned"
                        @click="visualStore.select(model.place.path, layer)"
                      >
                        {{ texture }}
                      </button>
                      <UButton
                        icon="i-lucide-eye"
                        color="neutral"
                        variant="ghost"
                        size="xs"
                        square
                        aria-label="Show"
                        @click="visualStore.hide(model.place.path, layer, false)"
                      />
                    </li>
                  </ul>
                </template>
              </UPopover>
            </template>
          </PictureViewport>
          <ChoiceGallery
            v-if="coatKey"
            :choices="coatChoices"
            :value="coatKey"
            title="Coat of Arms"
            shape="square"
            class="absolute top-2 left-2 w-80 max-w-[calc(100%-1rem)] rounded-lg border border-default bg-muted px-3 py-2.5 shadow-lg"
            @pick="(key) => visualStore.showCoat(model.place.path, key)"
          >
            <template #tile="{ choice }">
              <CoatTile :key="choice.value" :path="model.place.path" :coat-key="choice.value" />
            </template>
          </ChoiceGallery>
          <div
            v-if="!coat"
            class="pointer-events-none absolute inset-x-0 top-0 bottom-7 flex items-center justify-center p-6"
          >
            <UAlert
              v-if="error"
              class="pointer-events-auto max-w-120"
              color="error"
              variant="subtle"
              icon="i-lucide-circle-x"
              :title="`${coatKey} could not be drawn`"
              :description="describeError(error)"
              :actions="[
                {
                  label: 'Open in code',
                  icon: 'i-lucide-code',
                  color: 'neutral',
                  variant: 'outline',
                  onClick: openCode,
                },
                {
                  label: 'Try again',
                  icon: 'i-lucide-rotate-cw',
                  color: 'neutral',
                  variant: 'ghost',
                  onClick: () => void refetch(),
                },
              ]"
            />
            <UEmpty
              v-else-if="!coatKey"
              icon="i-lucide-shield"
              title="No coat of arms"
              description="This file defines no coat of arms."
              size="sm"
            />
            <span v-else class="flex items-center gap-2 text-12 text-dimmed">
              <UIcon name="i-lucide-loader-circle" class="size-4 animate-spin" />Drawing
            </span>
          </div>
        </div>
      </template>
      <template #panel="{ collapsed }">
        <CoatDetail v-if="!collapsed" :model="model" :coat="coat ?? null" @edit="edit" />
      </template>
    </USplitter>
    <CodeLink
      v-if="isCodeOpen && coat"
      :model="model"
      :code-editor="code?.view"
      :coat="coat"
      :boxes="layerBoxes"
    />
  </div>
</template>

<style scoped>
/* Each line is a pixel wide at any zoom. Every fifth is stronger, as are the edges that close the grid. */
.pmt-grid {
  --stroke: calc(1px / var(--zoom, 1));
  background-image:
    linear-gradient(to left, var(--line-2) var(--stroke), transparent 0),
    linear-gradient(to top, var(--line-2) var(--stroke), transparent 0),
    linear-gradient(to right, var(--line-2) var(--stroke), transparent 0),
    linear-gradient(to bottom, var(--line-2) var(--stroke), transparent 0),
    linear-gradient(to right, var(--line-1) var(--stroke), transparent 0),
    linear-gradient(to bottom, var(--line-1) var(--stroke), transparent 0);
  background-size:
    100% 100%,
    100% 100%,
    50% 50%,
    50% 50%,
    10% 10%,
    10% 10%;
}
</style>
