<script setup lang="ts">
import { computed } from "vue";

import SeverityIcon from "@/components/SeverityIcon.vue";
import { formatNumber } from "@/lib/format";
import type { Label } from "@internal/schema";

const { severities, tally } = defineProps<{
  /** The severities a finding has, the worst first. */
  severities: Label[];
  /** How many findings have each severity, by its key. */
  tally: Partial<Record<string, number>>;
}>();

// Every severity is shown, one at 0 too.
const counted = computed(() =>
  severities.map((severity) => ({
    key: severity.key ?? "",
    label: severity.label,
    count: tally[severity.key ?? ""] ?? 0,
  })),
);
</script>

<template>
  <span class="flex items-center gap-2 tabular-nums">
    <span
      v-for="severity in counted"
      :key="severity.key"
      class="flex items-center gap-1"
      :title="`${severity.label}: ${formatNumber(severity.count)}`"
    >
      <SeverityIcon :severity="severity.key" />
      {{ formatNumber(severity.count) }}
    </span>
  </span>
</template>
