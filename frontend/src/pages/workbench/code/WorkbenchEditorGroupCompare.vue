<script setup lang="ts">
import { computed } from "vue";

import CompareView from "@/components/CompareView.vue";
import type { Tab } from "@services/app";

import { listCompareSides } from "./tabs";
import { useCompareSide } from "./useCompareSide";

const { tab } = defineProps<{
  /** The compare's tab, which stays the same one. */
  tab: Tab;
}>();

const [leftSide, rightSide] = listCompareSides(tab);
const left = useCompareSide(leftSide);
const right = useCompareSide(rightSide);
const unread = computed(() => [left, right].find((side) => side.failure.value !== ""));
</script>

<template>
  <div v-if="unread" class="flex flex-col gap-1 p-4 text-13">
    <p class="text-highlighted">{{ unread.label.value }} could not be read.</p>
    <p class="text-dimmed">{{ unread.failure.value }}</p>
  </div>
  <p v-else-if="!left.model.value || !right.model.value" class="p-4 text-13 text-dimmed">
    Reading the two files…
  </p>
  <CompareView
    v-else
    :is-read-only="right.isReadOnly.value"
    :left-label="left.label.value"
    :left-model="left.model.value"
    :right-label="right.label.value"
    :right-model="right.model.value"
  />
</template>
