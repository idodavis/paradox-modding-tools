<script setup lang="ts">
import { formatNumber } from "@/lib/format";
import type { SentencePart } from "@internal/document";

const { sentence } = defineProps<{
  /** What a finding says, with each fact apart. */
  sentence: SentencePart[];
}>();

// The styles Go gives a fact that is written as the files write it.
const CODE_STYLES = ["code", "path"];
</script>

<template>
  <span>
    <template v-for="(sentencePart, position) in sentence" :key="position">
      <code
        v-if="CODE_STYLES.includes(sentencePart.style ?? '')"
        class="font-mono text-highlighted"
      >
        {{ sentencePart.text }}
      </code>
      <span v-else-if="sentencePart.style === 'mod'" class="font-medium text-highlighted">
        {{ sentencePart.text }}
      </span>
      <span v-else-if="sentencePart.style === 'language'" class="capitalize">
        {{ sentencePart.text }}
      </span>
      <template v-else-if="sentencePart.style === 'count'">
        {{ formatNumber(Number(sentencePart.text)) }}
      </template>
      <template v-else>{{ sentencePart.text }}</template>
    </template>
  </span>
</template>
