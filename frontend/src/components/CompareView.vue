<script setup lang="ts">
import * as monaco from "monaco-editor/editor/editor.api";
import {
  computed,
  onBeforeUnmount,
  onMounted,
  ref,
  shallowRef,
  useTemplateRef,
  watchEffect,
} from "vue";

import { formatCount } from "@/lib/format";
import { readKept, writeKept } from "@/lib/kept";
import { useMonaco } from "@/lib/useMonaco";

const {
  leftModel,
  rightModel,
  isReadOnly = true,
} = defineProps<{
  /** The two sides as Monaco's models, which whoever made them disposes of. */
  leftModel: monaco.editor.ITextModel;
  rightModel: monaco.editor.ITextModel;
  /** What names each side, as a mod's name and a relative path. */
  leftLabel: string;
  rightLabel: string;
  /** Whether the right side takes no typing. */
  isReadOnly?: boolean;
}>();

// How a compare is laid out is kept for every compare.
const IS_UNIFIED = "compare.isUnified";
const HAS_ALL_LINES = "compare.hasAllLines";
const LAYOUTS = [
  { label: "Split", value: "split" },
  { label: "Unified", value: "unified" },
];
const isUnified = ref(readKept("app", IS_UNIFIED, false));
const hasAllLines = ref(readKept("app", HAS_ALL_LINES, false));

function setLayout(layout: string | number) {
  isUnified.value = layout === "unified";
  writeKept("app", IS_UNIFIED, isUnified.value);
}

function setAllLines(value: boolean) {
  hasAllLines.value = value;
  writeKept("app", HAS_ALL_LINES, value);
}

const { editorOptions } = useMonaco();
const container = useTemplateRef("container");
const diffEditor = shallowRef<monaco.editor.IStandaloneDiffEditor>();
/** The changes between the two sides, and undefined until Monaco has compared them. */
const lineChanges = shallowRef<monaco.editor.ILineChange[]>();

onMounted(() => {
  if (container.value === null) {
    return;
  }

  const created = monaco.editor.createDiffEditor(container.value, {
    ...editorOptions.value,
    originalEditable: false,
    // Split stays split in a narrow pane: the user chose it.
    useInlineViewWhenSpaceIsLimited: false,
    experimental: { showMoves: true },
  });
  created.onDidUpdateDiff(() => (lineChanges.value = created.getLineChanges() ?? []));
  diffEditor.value = created;
});
onBeforeUnmount(() => diffEditor.value?.dispose());

watchEffect(() => diffEditor.value?.setModel({ original: leftModel, modified: rightModel }));
watchEffect(() =>
  diffEditor.value?.updateOptions({
    ...editorOptions.value,
    readOnly: isReadOnly,
    renderSideBySide: !isUnified.value,
    hideUnchangedRegions: { enabled: !hasAllLines.value },
  }),
);

/** Returns how many lines a change has on one side, whose end is 0 where it has none there. */
function countLines(start: number, end: number) {
  return end === 0 ? 0 : end - start + 1;
}

/** How many lines the right side adds and the left side loses, and undefined until compared. */
const lineCounts = computed(() => {
  if (lineChanges.value === undefined) {
    return undefined;
  }

  let added = 0;
  let removed = 0;
  for (const lineChange of lineChanges.value) {
    added += countLines(lineChange.modifiedStartLineNumber, lineChange.modifiedEndLineNumber);
    removed += countLines(lineChange.originalStartLineNumber, lineChange.originalEndLineNumber);
  }

  return { changes: formatCount(lineChanges.value.length, "change"), added, removed };
});
</script>

<template>
  <div class="flex h-full min-h-0 flex-col text-12">
    <div class="flex h-10 shrink-0 items-center justify-end gap-2 px-2 text-dimmed">
      <UFieldGroup size="xs">
        <UButton
          aria-label="Previous change"
          :disabled="!lineChanges?.length"
          icon="i-lucide-chevron-up"
          square
          title="Previous change"
          @click="diffEditor?.goToDiff('previous')"
        />
        <UButton
          aria-label="Next change"
          :disabled="!lineChanges?.length"
          icon="i-lucide-chevron-down"
          square
          title="Next change"
          @click="diffEditor?.goToDiff('next')"
        />
      </UFieldGroup>
      <span v-if="lineCounts === undefined">Comparing…</span>
      <span v-else class="flex gap-2 tabular-nums">
        {{ lineCounts.changes }}
        <span class="text-success">+{{ lineCounts.added }}</span>
        <span class="text-error">-{{ lineCounts.removed }}</span>
      </span>
      <USwitch
        class="mx-2"
        label="Show all lines"
        :model-value="hasAllLines"
        size="xs"
        @update:model-value="setAllLines"
      />
      <UTabs
        :content="false"
        :items="LAYOUTS"
        :model-value="isUnified ? 'unified' : 'split'"
        variant="pill"
        @update:model-value="setLayout"
      />
    </div>
    <!-- Split, each side's name stands over its own side. Unified, both are in one line. -->
    <div
      class="shrink-0 items-center gap-2 border-y border-default px-2 py-1.5"
      :class="isUnified ? 'flex' : 'grid grid-cols-2'"
    >
      <span class="flex min-w-0">
        <UBadge
          class="min-w-0"
          color="error"
          icon="i-lucide-minus"
          :label="leftLabel"
          :title="leftLabel"
          variant="outline"
        />
      </span>
      <UIcon v-if="isUnified" class="size-3.5 shrink-0 text-dimmed" name="i-lucide-arrow-right" />
      <span class="flex min-w-0">
        <UBadge
          class="min-w-0"
          color="success"
          icon="i-lucide-plus"
          :label="rightLabel"
          :title="rightLabel"
          variant="outline"
        />
      </span>
    </div>
    <div ref="container" class="min-h-0 flex-1" />
  </div>
</template>
