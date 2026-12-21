<script setup lang="ts">
import { computed } from "vue";

import SeverityIcon from "@/components/SeverityIcon.vue";
import { formatNumber } from "@/lib/format";
import type { Label } from "@internal/schema";

const {
  severities,
  tally,
  shape = "icons",
} = defineProps<{
  /** The severities a finding has, the worst first. */
  severities: Label[];
  /** How many findings have each severity, by its key. */
  tally: Partial<Record<string, number>>;
  /** Each count after its severity's icon, or alone in a chip of its severity's color. */
  shape?: "icons" | "chips";
}>();

const counted = computed(() =>
  severities.flatMap((severity) => {
    const count = tally[severity.key ?? ""] ?? 0;

    return count > 0 ? [{ key: severity.key ?? "", label: severity.label, count }] : [];
  }),
);
</script>

<template>
  <span class="flex items-center tabular-nums" :class="shape === 'chips' ? 'gap-1' : 'gap-2'">
    <span
      v-for="severity in counted"
      :key="severity.key"
      class="flex items-center gap-1"
      :class="
        shape === 'chips'
          ? 'h-4.5 rounded-chip bg-[color-mix(in_srgb,currentColor_18%,transparent)] px-1.5 text-11 font-medium'
          : ''
      "
      :style="shape === 'chips' ? { color: `var(--severity-${severity.key})` } : undefined"
      :title="`${severity.label}: ${formatNumber(severity.count)}`"
    >
      <SeverityIcon v-if="shape === 'icons'" :severity="severity.key" />
      {{ formatNumber(severity.count) }}
    </span>
    <span
      v-if="counted.length === 0 && shape === 'icons'"
      class="flex items-center gap-1 text-dimmed"
    >
      <UIcon class="size-3.5" name="i-lucide-circle-check" />
      No problems
    </span>
  </span>
</template>
