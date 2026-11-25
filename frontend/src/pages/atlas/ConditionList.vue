<!-- Conditions in words: one a line, a rail for each level, a tag on a block that joins conditions. -->
<script setup lang="ts">
import type { Condition } from "@services/atlas/models";

defineProps<{ conditions: Condition[] }>();

const TAG = "rounded-[4px] px-1.5 text-11 leading-4.5 font-medium";
const DENIED = "bg-(--red-soft) text-(--red)";

/** trimDatabase returns a written name without the database before its colon, as hussite for religion:hussite. */
function trimDatabase(text: string): string {
  return text.slice(text.indexOf(":") + 1);
}
</script>

<template>
  <ul class="flex min-w-0 flex-col">
    <li v-for="(condition, position) in conditions" :key="position" class="flex min-w-0 flex-col">
      <span class="flex min-h-6 min-w-0 flex-wrap items-center gap-x-1.5 text-12 leading-6">
        <span v-if="condition.negated && !condition.joins" :class="[TAG, DENIED]">not</span>
        <span v-if="condition.subject" class="wrap-anywhere text-(--purple)">{{
          trimDatabase(condition.subject)
        }}</span>
        <span
          v-if="condition.conditions?.length && condition.joins"
          :class="[TAG, condition.negated ? DENIED : 'bg-(--orange-soft) text-(--orange)']"
          >{{ condition.text }}</span
        >
        <span
          v-else-if="condition.text"
          class="font-medium"
          :class="condition.conditions?.length ? 'text-(--purple)' : 'text-(--syn-field)'"
          >{{ condition.text }}</span
        >
        <b
          v-if="condition.title || condition.value"
          class="font-semibold wrap-anywhere"
          :class="condition.title ? 'text-(--blue)' : 'text-(--fg-1)'"
          :title="condition.title ? condition.value : undefined"
          >{{ condition.title || trimDatabase(condition.value ?? "") }}</b
        >
      </span>
      <ConditionList
        v-if="condition.conditions?.length"
        :conditions="condition.conditions"
        class="ms-1.5 border-s border-(--line-2) ps-2.5"
      />
    </li>
  </ul>
</template>
