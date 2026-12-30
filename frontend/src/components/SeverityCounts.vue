<script setup lang="ts">
import { useQuery } from "@pinia/colada";
import { computed } from "vue";

import { describeCount } from "@/lib/format";
import { severitiesQuery } from "@/queries/health";
import type { Tally } from "@services/health/models";

const { counts = undefined } = defineProps<{
  /** How many diagnostics there are of each severity. */
  counts?: Tally["counts"];
}>();

const { data: severities } = useQuery(severitiesQuery);
const marks = computed(() =>
  (severities.value ?? [])
    .filter((row) => row.counts && counts?.[row.key])
    .map((row) => ({ ...row, count: describeCount(counts?.[row.key] ?? 0) })),
);
</script>

<template>
  <span class="flex shrink-0 items-center gap-2 text-11 tabular-nums">
    <span
      v-for="mark in marks"
      :key="mark.key"
      :title="`${mark.label}: ${mark.count}`"
      class="flex items-center gap-0.5"
      :style="{ color: `var(--ui-${mark.color})` }"
    >
      <UIcon :name="mark.icon" class="size-3" />
      {{ mark.count }}
    </span>
    <span v-if="!marks.length" class="flex items-center gap-0.5 text-success">
      <UIcon name="i-lucide-circle-check" class="size-3" />
      No problems
    </span>
  </span>
</template>
