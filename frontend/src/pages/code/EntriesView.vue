<script setup lang="ts">
import { useQuery } from "@pinia/colada";
import { createReusableTemplate, refDebounced } from "@vueuse/core";
import type { IRange } from "monaco-editor";
import { computed, shallowRef, useTemplateRef } from "vue";

import { matchQuery, toSentence } from "@/lib/format";
import { loadQuery } from "@/lib/query";
import { outlineQuery } from "@/queries/editor";
import { coatQuery, coatsQuery } from "@/queries/visual";
import { useEditorStore } from "@/stores/editor";
import { useVisualStore } from "@/stores/visual";
import { useWorkspaceStore } from "@/stores/workspace";
import type { DocumentSymbol } from "@services/editor/models";

import { drawCoat } from "./visual/coat";
import CoatDialog from "./visual/CoatDialog.vue";

/** The heading over the entries of one kind, with how many there are. */
interface Heading {
  heading: string;
  count: number;
}

/** A definition of the file, or a coat where the Visual view is open. */
interface Entry {
  key: string;
  range: IRange;
  title?: string;
}

type Row = Heading | { entry: Entry };

const visualStore = useVisualStore();
const editorStore = useEditorStore();
const workspaceStore = useWorkspaceStore();
const overlay = useOverlay();
const scroll = useTemplateRef<{ virtualizer?: { range?: { startIndex: number } | null } }>(
  "scroll",
);
const [DefineHeading, ReuseHeading] = createReusableTemplate<{ row: Heading }>();

const place = computed(() => editorStore.activeFile());
const isVisual = computed(() => editorStore.viewOf(editorStore.activeTab()) === "Visual");
const { data: coats } = useQuery(() => ({
  ...coatsQuery(place.value?.path ?? ""),
  enabled: workspaceStore.isOpen() && !!place.value && isVisual.value,
}));
const { data: outline } = useQuery(() => ({
  ...outlineQuery(place.value?.path ?? ""),
  enabled: workspaceStore.isOpen() && !!place.value && !isVisual.value,
}));
const symbols = computed(() => flatten(outline.value ?? []));
const count = computed(() => (isVisual.value ? (coats.value ?? []) : symbols.value).length);
const drawnCoat = computed(() => (place.value ? visualStore.file(place.value.path).coat : null));

const search = shallowRef("");
const query = refDebounced(search, 150);
const rows = computed<Row[]>(() => {
  if (isVisual.value) {
    return (coats.value ?? [])
      .filter(({ key, title }) => matchQuery(query.value, key, title))
      .map((entry) => ({ entry }));
  }

  const matches = symbols.value.filter(({ name, title }) => matchQuery(query.value, name, title));

  return [...Map.groupBy(matches, ({ database }) => database).values()].flatMap((group) => [
    { heading: group[0].kind, count: group.length },
    ...group.map(({ name, range, title }) => ({ entry: { key: name, range, title } })),
  ]);
});
// The heading of the top row's kind, drawn over the list so it stays at the top while its rows scroll.
const pinned = computed(() => {
  const top = scroll.value?.virtualizer?.range?.startIndex ?? 0;
  if (rows.value[top] && "heading" in rows.value[top]) return undefined;

  return rows.value.slice(0, top).findLast((row): row is Heading => "heading" in row);
});
const canvases = new WeakSet<HTMLCanvasElement>();

/** Lists symbols together with the symbols nested in them of the same database, in file order. */
function flatten(nested: DocumentSymbol[]): DocumentSymbol[] {
  return nested.flatMap((symbol) => [
    symbol,
    ...flatten((symbol.children ?? []).filter((child) => child.database === symbol.database)),
  ]);
}

function openEntry({ key, range }: Entry): void {
  if (!place.value) return;
  if (isVisual.value) visualStore.showCoat(place.value.path, key);
  else
    editorStore.show(place.value, { lineNumber: range.startLineNumber, column: range.startColumn });
}

/** Draws a coat's picture on a canvas in the list, once per canvas. */
async function drawThumbnail(canvas: unknown, key: string): Promise<void> {
  if (!(canvas instanceof HTMLCanvasElement) || canvases.has(canvas) || !place.value) return;
  canvases.add(canvas);
  const coat = await loadQuery(coatQuery({ path: place.value.path, key, picks: {} }));
  if (coat) await drawCoat(canvas, coat, 64);
}
</script>

<template>
  <div class="flex min-h-0 flex-1 flex-col">
    <DefineHeading v-slot="{ row }">
      <div class="flex h-7 items-center gap-2 bg-muted px-3 text-11 font-semibold text-dimmed">
        <span class="truncate">{{ toSentence(row.heading) }}</span>
        <span class="ms-auto font-normal tabular-nums">{{ row.count }}</span>
      </div>
    </DefineHeading>
    <div class="flex h-9 shrink-0 items-center gap-1.5 ps-3 pe-1.5 font-semibold text-toned">
      In This File<span class="font-normal text-dimmed">{{ count }}</span>
      <span class="grow" />
      <UTooltip v-if="isVisual && !place?.readOnly" text="New coat of arms">
        <UButton
          icon="i-lucide-plus"
          aria-label="New coat of arms"
          variant="ghost"
          color="neutral"
          size="xs"
          square
          @click="void overlay.create(CoatDialog).open()"
        />
      </UTooltip>
    </div>
    <template v-if="count">
      <UInput
        v-model="search"
        icon="i-lucide-search"
        size="sm"
        placeholder="Find a definition"
        class="mx-2 mb-1.5"
      />
      <div class="relative flex min-h-0 flex-1 flex-col">
        <div v-if="pinned" class="absolute inset-x-0 top-0 z-10">
          <ReuseHeading :row="pinned" />
        </div>
        <UScrollArea
          ref="scroll"
          v-slot="{ item }"
          :items="rows"
          :virtualize="{ estimateSize: isVisual ? 76 : 40, overscan: 8 }"
          class="min-h-0 flex-1"
        >
          <ReuseHeading v-if="'heading' in item" :row="item" />
          <button
            v-else-if="isVisual"
            type="button"
            class="flex h-19 w-full min-w-0 items-center gap-2.5 px-3 text-start hover:bg-accented"
            :class="
              item.entry.key === drawnCoat &&
              'bg-(--accent-soft) shadow-[inset_2px_0_0_var(--accent)]'
            "
            :title="item.entry.key"
            @click="openEntry(item.entry)"
          >
            <canvas
              :key="item.entry.key"
              :ref="(element) => void drawThumbnail(element, item.entry.key)"
              class="h-16 w-24 shrink-0 object-contain"
            />
            <span class="flex min-w-0 grow flex-col">
              <span class="flex min-w-0 items-baseline gap-2">
                <span class="truncate font-mono text-12 text-highlighted">{{
                  item.entry.key
                }}</span>
                <span class="ms-auto shrink-0 text-11 text-dimmed"
                  >L{{ item.entry.range.startLineNumber }}</span
                >
              </span>
              <span class="truncate text-11 text-dimmed first-letter:uppercase">{{
                item.entry.title
              }}</span>
            </span>
          </button>
          <button
            v-else
            type="button"
            class="flex w-full min-w-0 flex-col px-3 py-1 text-start hover:bg-accented"
            :title="item.entry.key"
            @click="openEntry(item.entry)"
          >
            <span class="flex min-w-0 items-baseline gap-2">
              <span class="truncate text-highlighted" :class="!item.entry.title && 'font-mono'">
                {{ item.entry.title || item.entry.key }}
              </span>
              <span class="ms-auto shrink-0 text-11 text-dimmed tabular-nums">
                {{ item.entry.range.startLineNumber }}
              </span>
            </span>
            <span v-if="item.entry.title" class="truncate font-mono text-11 text-dimmed">{{
              item.entry.key
            }}</span>
          </button>
        </UScrollArea>
      </div>
    </template>
    <UEmpty
      v-else
      icon="i-lucide-shapes"
      title="No definitions"
      description="Open a script, GUI or localization file to list its definitions."
      variant="naked"
      size="sm"
      class="flex-1"
    />
  </div>
</template>
