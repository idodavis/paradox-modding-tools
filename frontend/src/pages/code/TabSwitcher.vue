<script setup lang="ts">
import { useEventBus, useEventListener } from "@vueuse/core";
import { shallowRef } from "vue";

import { useEditorStore } from "@/stores/editor";
import { COMMAND_BUS } from "@/stores/windows";

import { describeTab } from "./editor/tabs";

const editorStore = useEditorStore();
// The open tabs while the shortcut's Ctrl is held, and the position of the one that opens.
const rows = shallowRef<ReturnType<typeof describeTab>[]>([]);
const picked = shallowRef(0);

useEventBus(COMMAND_BUS).on((command, isHeld: unknown) => {
  if (command !== "editor.lastTab") return;
  if (!rows.value.length) {
    rows.value = editorStore.listUsed().map(describeTab);
    picked.value = 0;
  }

  step(1);
  if (!isHeld) open();
});
useEventListener(
  window,
  "keydown",
  (event) => {
    if (!rows.value.length || (event.key !== "Escape" && !(event.key === "Tab" && event.shiftKey)))
      return;
    event.preventDefault();
    event.stopPropagation();
    if (event.key === "Escape") rows.value = [];
    else step(-1);
  },
  { capture: true },
);
useEventListener(window, "keyup", (event) => event.ctrlKey || event.altKey || open(), {
  capture: true,
});
useEventListener(window, "blur", () => (rows.value = []));

function step(by: number): void {
  picked.value = (picked.value + by + rows.value.length) % rows.value.length;
}

function open(): void {
  const row = rows.value[picked.value];
  if (!row) return;
  rows.value = [];
  editorStore.open(row.tab, row.tabPlace);
}
</script>

<template>
  <ul
    v-if="rows.length"
    class="fixed inset-x-0 top-14 z-50 mx-auto max-h-1/2 w-120 max-w-full overflow-y-auto rounded-lg border border-accented bg-elevated p-1 text-13 shadow-lg"
    aria-label="Open tabs"
  >
    <li
      v-for="(row, index) in rows"
      :key="row.tab.id"
      class="flex h-7 items-center gap-2 rounded-md px-2 whitespace-nowrap"
      :class="index === picked ? 'bg-(--accent-soft) text-highlighted' : 'text-toned'"
      :aria-current="index === picked"
    >
      <img v-if="row.icon && !row.symbol" :src="row.icon" alt="" class="size-3.5 shrink-0" />
      <UIcon v-else :name="row.symbol || 'i-lucide-file'" class="size-3.5 shrink-0 text-dimmed" />
      <span class="shrink-0">{{ row.label }}</span>
      <span class="truncate text-11 text-dimmed">{{ row.suffix || row.tabPlace?.folder }}</span>
    </li>
  </ul>
</template>
