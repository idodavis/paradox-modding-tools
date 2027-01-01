<script setup lang="ts">
import { computed } from "vue";

import { findKbds } from "@/app/commands";

/** Keys the editor owns, and commands shown with the keys the user set. */
const HINTS: { text: string; keys?: string[]; command?: string }[] = [
  { command: "editor.goToFile", text: "open a file" },
  { command: "editor.findInFiles", text: "search the files" },
  { command: "palette.open", text: "commands and settings" },
  { keys: ["Hover"], text: "what a word is" },
  { keys: ["Ctrl", "Click"], text: "where it is defined" },
  { keys: ["F2"], text: "rename it everywhere" },
  { command: "editor.back", text: "back to where you were" },
  { command: "editor.toggleWiki", text: "the Wiki for this file" },
  { command: "editor.openAlmanac", text: "the definition in Almanac" },
];

const hints = computed(() =>
  HINTS.map(({ text, keys = [], command }) => ({
    text,
    keys: command ? findKbds(command) : keys,
  })).filter(({ keys }) => keys.length),
);
</script>

<template>
  <div class="flex min-h-0 flex-1 overflow-y-auto bg-(--bg-0) p-6">
    <div class="m-auto flex flex-col gap-2.5">
      <span
        v-for="hint in hints"
        :key="hint.text"
        class="flex items-center gap-2 text-12 text-toned"
      >
        <span class="flex w-28 shrink-0 justify-end gap-1">
          <UKbd v-for="key in hint.keys" :key="key" :value="key" />
        </span>
        {{ hint.text }}
      </span>
    </div>
  </div>
</template>
