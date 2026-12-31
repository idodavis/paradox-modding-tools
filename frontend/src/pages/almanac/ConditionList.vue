<!-- The conditions in a pill's box: a line each behind a dot, green where it must hold and red where it must not, and
     a block a box of its own inside, a shade darker each level. What grants a parameter takes a word for its dot. -->
<script setup lang="ts">
import type { Condition } from "@services/almanac/models";
import ConditionPhrase, { describeHaving, isGranter, phrase } from "./ConditionPhrase.vue";

const {
  conditions,
  refused = false,
  depth = 0,
} = defineProps<{
  conditions: Condition[];
  /** Whether a block around the list negates it, as "none of" and "must be false" do. */
  refused?: boolean;
  /** How many blocks deep the list is, which picks its box's shade. */
  depth?: number;
}>();

const SHADES = ["bg-(--bg-2)", "bg-(--bg-1)", "bg-(--bg-0)"];

/** isRefused reports whether a condition must not hold: negated once, by itself or by a block around it. */
function isRefused(condition: Condition): boolean {
  return refused !== (!!condition.negated && !condition.class);
}
</script>

<template>
  <div class="flex flex-col gap-1">
    <template v-for="(condition, position) in conditions" :key="position">
      <div
        v-if="condition.conditions?.length"
        class="flex flex-col gap-1 rounded-[0.3125rem] border border-default px-2.5 py-1"
        :class="SHADES[depth % SHADES.length]"
      >
        <ConditionPhrase :pieces="phrase(condition, refused)" />
        <ConditionList
          :conditions="condition.conditions"
          :refused="refused !== !!condition.negated"
          :depth="depth + 1"
        />
      </div>
      <span v-else class="flex items-start gap-2">
        <span
          v-if="isGranter(condition)"
          class="shrink-0 leading-6 whitespace-nowrap"
          :class="isRefused(condition) ? 'text-(--red-text)' : 'text-(--green-text)'"
          >{{ describeHaving(condition, isRefused(condition)) }}</span
        >
        <span
          v-else
          class="mt-2 size-1.5 shrink-0 rounded-full"
          :class="isRefused(condition) ? 'bg-(--red)' : 'bg-(--green)'"
        />
        <ConditionPhrase :pieces="phrase(condition, isRefused(condition))" />
      </span>
    </template>
  </div>
</template>
