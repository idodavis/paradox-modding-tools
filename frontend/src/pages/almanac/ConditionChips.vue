<!-- What a fact holds under, as chips on its line: the definitions that grant it, the one it names, or the words. -->
<script setup lang="ts">
import type { Condition, Node } from "@services/almanac/models";
import NodePicture, { labelOf } from "./NodePicture.vue";

defineProps<{ conditions: Condition[] }>();

/** A Chip is one chip of a condition: a definition with its picture, or words. */
type Chip = { key: string; node?: Node; label: string; tooltip: string };

/** The most definitions a condition shows as chips; past them, one chip counts them and names them in its tooltip. */
const MOST_NODES = 2;
const CHIP =
  "inline-flex max-w-full items-center gap-1 rounded-sm bg-(--bg-3) px-1.5 text-11 leading-4.5 text-(--fg-2)";

function listChips(condition: Condition): Chip[] {
  const nodes = condition.nodes ?? [];
  const describe = (node: Node) => `${labelOf(node)} · ${node.what}`;
  if (nodes.length > MOST_NODES) {
    return [{ key: "nodes", label: `one of ${nodes.length}`, tooltip: nodes.map(describe).join("\n") }];
  }
  if (nodes.length) return nodes.map((node) => ({ key: node.id, node, label: labelOf(node), tooltip: describe(node) }));
  const text = [condition.text, condition.title].filter(Boolean).join(" ");
  return [{ key: "text", label: text, tooltip: text }];
}
</script>

<template>
  <span class="inline-flex flex-wrap items-center gap-1 align-middle">
    <span v-for="(condition, position) in conditions" :key="position" class="inline-flex flex-wrap items-center gap-1">
      <span v-if="condition.negated" class="text-11 font-medium text-(--red)">not</span>
      <span v-for="chip in listChips(condition)" :key="chip.key" :class="CHIP" :title="chip.tooltip">
        <NodePicture v-if="chip.node" :node="chip.node" class="size-3.5" />
        <span class="truncate">{{ chip.label }}</span>
      </span>
    </span>
  </span>
</template>
