<script setup lang="ts">
import { computed } from "vue";

import { startsInRange } from "@/lib/file";
import { findCategoryColor } from "@/lib/syntax";
import type { FileFinding, SheetCell } from "@services/editor";

const {
  cell,
  findings,
  oldValue = undefined,
} = defineProps<{
  cell: SheetCell;
  /** The findings whose first site is in the cell. */
  findings: FileFinding[];
  /** What the cell held before the last act changed it, and undefined where that changed nothing. */
  oldValue?: string;
}>();

// A block's first line stands for it, so a finding of a later line shows on the count of the rest.
const shown = computed(() => (cell.isBlock ? cell.first : cell));
const isShownFound = computed(() => findings.some(isOfShown));
const isRestFound = computed(() => findings.some((finding) => !isOfShown(finding)));

function isOfShown(finding: FileFinding) {
  return shown.value != null && startsInRange(finding.sites?.[0], shown.value.range);
}
</script>

<template>
  <span v-if="cell.isBlock && shown" class="truncate text-muted">{{ shown.keyTitle }}</span>
  <span
    v-if="shown"
    class="truncate"
    :class="{ 'underline decoration-error decoration-wavy': isShownFound }"
    :style="{ color: findCategoryColor(shown.category) }"
    :title="shown.valueTitle ? shown.value : undefined"
  >
    {{ shown.valueTitle || shown.value }}
  </span>
  <span
    v-if="cell.lineCount > 1"
    class="shrink-0"
    :class="isRestFound ? 'text-muted underline decoration-error decoration-wavy' : 'text-dimmed'"
  >
    +{{ cell.lineCount - 1 }}
  </span>
  <s v-if="oldValue !== undefined" class="shrink-0 text-11 text-dimmed">{{ oldValue }}</s>
</template>
