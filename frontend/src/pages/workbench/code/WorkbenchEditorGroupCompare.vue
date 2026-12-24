<script setup lang="ts">
import * as monaco from "monaco-editor/editor/editor.api";
import { computed, onBeforeUnmount, onMounted, shallowRef, useTemplateRef, watch } from "vue";

import { useMonaco } from "@/app/useMonaco";
import { formatCount } from "@/lib/format";
import { listCompareSides } from "@/lib/tabs";
import { useKept } from "@/lib/useKept";
import type { Tab } from "@services/app";

import { useCompareSide } from "./useCompareSide";

const { tab } = defineProps<{
  /** The compare's tab, which stays the same one. */
  tab: Tab;
}>();

const [leftSide, rightSide] = listCompareSides(tab);
const left = useCompareSide(leftSide);
const right = useCompareSide(rightSide);
const unread = computed(() => [left, right].find((side) => side.failure.value !== ""));

// How a compare is laid out is kept for every compare.
const LAYOUTS = [
  { label: "Split", value: "split" },
  { label: "Unified", value: "unified" },
];
const isUnified = useKept("app", "compare.isUnified", false);
const hasAllLines = useKept("app", "compare.hasAllLines", false);

function setLayout(layout: string | number) {
  isUnified.value = layout === "unified";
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
    // A change is taken by typing, and its + or - stands apart from the code.
    renderMarginRevertIcon: false,
    renderGutterMenu: false,
    lineDecorationsWidth: 20,
  });
  created.onDidUpdateDiff(() => (lineChanges.value = created.getLineChanges() ?? []));
  diffEditor.value = created;
});
onBeforeUnmount(() => {
  diffEditor.value?.setModel(null);
  diffEditor.value?.dispose();
  // Monaco's lists take their tooltips from the editor made last, and none opens again once that
  // was a compare that is gone. So a plain editor is made after it, whose own stay.
  monaco.editor.create(document.createElement("div")).dispose();
});

// The diff editor is read by a getter, so that a change of its own state runs nothing here.
watch(
  [() => diffEditor.value, () => left.model.value, () => right.model.value],
  ([created, original, modified]) => {
    if (created && original && modified) {
      created.setModel({ original, modified });
    }
  },
);
watch(
  [() => diffEditor.value, editorOptions, isUnified, hasAllLines, () => right.isReadOnly.value],
  ([created, options, unified, allLines, isReadOnly]) =>
    created?.updateOptions({
      ...options,
      readOnly: isReadOnly,
      renderSideBySide: !unified,
      hideUnchangedRegions: { enabled: !allLines },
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
  <UEmpty
    v-if="unread"
    class="h-full"
    :description="unread.failure.value"
    icon="i-lucide-file-x"
    :title="`${unread.label.value} could not be read.`"
    variant="naked"
  />
  <!-- The diff editor is made once, so its element stays while a side cannot be read. -->
  <div v-show="!unread" class="flex h-full min-h-0 flex-col text-12">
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
      <USwitch v-model="hasAllLines" class="mx-2" label="Show all lines" size="xs" />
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
          :label="left.label.value"
          :title="left.label.value"
          variant="outline"
        />
      </span>
      <UIcon v-if="isUnified" class="size-3.5 shrink-0 text-dimmed" name="i-lucide-arrow-right" />
      <span class="flex min-w-0">
        <UBadge
          class="min-w-0"
          color="success"
          icon="i-lucide-plus"
          :label="right.label.value"
          :title="right.label.value"
          variant="outline"
        />
      </span>
    </div>
    <p v-if="!left.model.value || !right.model.value" class="p-4 text-13 text-dimmed">
      Reading the two files…
    </p>
    <div v-show="left.model.value && right.model.value" ref="container" class="min-h-0 flex-1" />
  </div>
</template>

<style scoped>
/* Monaco has no theme color for the number of a changed line. */
:deep(div:has(> .gutter-insert) > .line-numbers) {
  color: var(--ui-success);
}
:deep(div:has(> .gutter-delete) > .line-numbers) {
  color: var(--ui-error);
}
</style>
