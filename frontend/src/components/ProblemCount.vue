<script setup lang="ts">
import { sumBy } from "es-toolkit";
import { computed } from "vue";

import { describeCount } from "@/lib/format";
import type { CheckCount } from "@services/health/models";

import { useSeverities } from "./useSeverities";

const { checks = [] } = defineProps<{
  /** The checks that count against a mod, as `listModChecks` gives them. */
  checks?: CheckCount[];
}>();

const { severities } = useSeverities();
const worst = computed(() =>
  severities.value?.find(({ key }) => checks.some(({ severity }) => severity === key)),
);
</script>

<template>
  <span
    v-if="worst"
    class="flex items-center gap-1 overflow-hidden text-12 tabular-nums"
    :class="`text-${worst.color}`"
  >
    <UIcon :name="worst.icon" class="size-3.5 shrink-0" />
    {{ describeCount(sumBy(checks, ({ count }) => count)) }}
  </span>
  <span v-else />
</template>
