<script setup lang="ts">
import { computed } from "vue";

import { splitMatched } from "@/lib/match";
import type { Range } from "@internal/jomini";

const { text, ranges = [] } = defineProps<{
  text: string;
  /** Where a search fits the text, as Go's match gives it. */
  ranges?: Range[];
}>();

const pieces = computed(() => splitMatched(text, ranges));
</script>

<template>
  <span>
    <template v-for="(piece, position) in pieces" :key="position">
      <mark v-if="piece.isMatched" class="bg-transparent font-semibold text-highlighted">
        {{ piece.text }}
      </mark>
      <template v-else>{{ piece.text }}</template>
    </template>
  </span>
</template>
