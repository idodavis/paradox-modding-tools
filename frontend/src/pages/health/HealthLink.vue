<script setup lang="ts">
import { computed } from "vue";

import FactText from "@/components/FactText.vue";
import { useSeverities } from "@/components/useSeverities";
import type { SentenceSegment } from "@internal/facts/models";

const { severity, sentence } = defineProps<{
  /** The other diagnostic's severity. */
  severity: string;
  sentence: readonly SentenceSegment[];
}>();
const emit = defineEmits<{ open: [] }>();

const { findSeverity } = useSeverities();
const mark = computed(() => findSeverity(severity));
</script>

<template>
  <button
    type="button"
    class="flex items-start gap-2.5 text-start text-13 leading-5.25 text-toned hover:text-highlighted"
    @click="emit('open')"
  >
    <UIcon
      :name="mark?.icon ?? 'i-lucide-info'"
      class="mt-0.75 size-3.5 shrink-0"
      :style="{ color: `var(--ui-${mark?.color})` }"
    />
    <span class="grow"><FactText :segments="sentence" /></span>
    <UIcon name="i-lucide-chevron-right" class="mt-0.75 size-3.5 shrink-0 text-dimmed" />
  </button>
</template>
