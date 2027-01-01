<script setup lang="ts">
import { computed } from "vue";

import { findCommand, findKbds } from "@/app/commands";
import RecentFile from "@/components/RecentFile.vue";
import { useEditorStore } from "@/stores/editor";

/** Each row runs a command of the app. */
const STARTS = [
  { id: "editor.goToFile", label: "Open a file…" },
  { id: "editor.findInFiles", label: "Search the files…" },
  { id: "palette.open", label: "Commands and settings…" },
  { id: "game.launch", label: "Launch the game" },
].map((start) => ({ ...start, command: findCommand(start.id) }));
/** Keys the editor owns, and commands shown with the keys the user set. */
const KNOWN: { note: string; keys?: string[]; command?: string }[] = [
  { keys: ["Hover"], note: "what a word is" },
  { keys: ["Ctrl", "Click"], note: "where it is defined" },
  { keys: ["F2"], note: "rename it everywhere" },
  { command: "editor.back", note: "back to where you were" },
  { command: "editor.toggleWiki", note: "the Wiki for this file" },
  { command: "editor.openAlmanac", note: "the definition in Almanac" },
];

const editor = useEditorStore();
const recent = computed(() => editor.listRecent());
const known = computed(() =>
  KNOWN.map((hint) => ({
    note: hint.note,
    keys: hint.command ? findKbds(hint.command) : (hint.keys ?? []),
  })).filter((hint) => hint.keys.length),
);
</script>

<template>
  <div class="flex min-h-0 flex-1 flex-col items-center overflow-y-auto bg-(--bg-0) px-6 py-9">
    <div class="flex w-205 max-w-full flex-col gap-6.5">
      <div class="grid grid-cols-2 gap-8">
        <section class="flex flex-col gap-1">
          <h2 class="px-2 pb-1 text-12 font-semibold text-dimmed">Start</h2>
          <UButton
            v-for="start in STARTS"
            :key="start.id"
            :label="start.label"
            :icon="start.command?.icon"
            block
            variant="ghost"
            color="neutral"
            class="h-7.5 justify-start"
            @click="start.command?.onSelect?.($event)"
          >
            <template #trailing>
              <span class="ms-auto flex gap-1">
                <UKbd v-for="key in findKbds(start.id)" :key="key" :value="key" />
              </span>
            </template>
          </UButton>
        </section>
        <section class="flex flex-col gap-1">
          <h2 class="px-2 pb-1 text-12 font-semibold text-dimmed">Recent Files</h2>
          <RecentFile
            v-for="place in recent"
            :key="place.foldedPath"
            :path="place.path"
            @open="editor.show($event)"
          />
          <p v-if="!recent.length" class="px-2 text-12 text-dimmed">Files you open show here.</p>
        </section>
      </div>

      <section v-if="known.length" class="flex flex-col gap-2.5">
        <h2 class="px-2 text-12 font-semibold text-dimmed">Shortcuts</h2>
        <div class="grid grid-cols-3 gap-x-6 gap-y-2.5 px-2">
          <span
            v-for="hint in known"
            :key="hint.note"
            class="flex items-center gap-2 text-12 text-toned"
          >
            <span class="flex shrink-0 gap-1"
              ><UKbd v-for="key in hint.keys" :key="key" :value="key"
            /></span>
            {{ hint.note }}
          </span>
        </div>
      </section>
    </div>
  </div>
</template>
