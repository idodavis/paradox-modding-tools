<script setup lang="ts">
import { useEventListener } from "@vueuse/core";
import { computed, ref, shallowRef } from "vue";

import { findCommandPage, writeShortcut } from "@/app/commands";
import type { Command } from "@/app/commands";
import { PAGES } from "@/app/pages";
import { useCommands } from "@/app/useCommands";

/** The shortcuts the user changed, by a command's id. */
const changed = defineModel<Record<string, string[]>>({ required: true });

const { commands } = useCommands();

// One row a shortcut, and one with no keys for a command that has none.
interface ShortcutRow {
  command: Command;
  /** The title of the one page the command applies on, and "" where it applies on any. */
  pageTitle: string;
  keys: string;
  /** The shortcut's place among the command's. */
  position: number;
  shortcuts: string[];
}

const shortcutRows = computed<ShortcutRow[]>(() =>
  commands.value.flatMap(({ command, shortcuts }) => {
    const pageName = findCommandPage(command);
    const pageTitle = PAGES.find((page) => page.name === pageName)?.title ?? "";

    return (shortcuts.length > 0 ? shortcuts : [""]).map((keys, position) => ({
      command,
      pageTitle,
      keys,
      position,
      shortcuts,
    }));
  }),
);

// The shortcut that takes the next keys pressed, with why the last keys pressed were refused. It
// is held shallowly, so that its command is the table's own row and equal to it.
const taking = shallowRef<ShortcutRow>();
const refusal = ref("");

function isTaking(shortcutRow: ShortcutRow) {
  return (
    taking.value?.command === shortcutRow.command && taking.value.position === shortcutRow.position
  );
}

function take(shortcutRow: ShortcutRow) {
  taking.value = shortcutRow;
  refusal.value = "";
}

function resetShortcuts(command: Command) {
  changed.value = Object.fromEntries(
    Object.entries(changed.value).filter(([id]) => id !== command.id),
  );
}

// Escape keeps the old keys and Backspace takes them off. Keys that another command has are
// refused, and the shortcut goes on waiting. The rest of the frontend hears nothing of the keys
// taken here.
useEventListener(
  window,
  "keydown",
  (event) => {
    const keys = writeShortcut(event);
    if (taking.value === undefined || keys === "") {
      return;
    }

    event.preventDefault();
    event.stopPropagation();

    const { command, position } = taking.value;
    const shortcuts = [...taking.value.shortcuts];
    const holder = commands.value.find((listed) => listed.shortcuts.includes(keys))?.command;

    if (keys === "backspace") {
      shortcuts.splice(position, 1);
    } else if (holder !== undefined && holder !== command) {
      refusal.value = `${keys.replaceAll("_", " ")} already runs ${holder.label}`;

      return;
    } else if (keys !== "escape") {
      shortcuts[position] = keys;
    }

    // Keys set back to the command's own are no change.
    if (shortcuts.join() === command.shortcuts.join()) {
      resetShortcuts(command);
    } else if (keys !== "escape") {
      changed.value = { ...changed.value, [command.id]: shortcuts };
    }
    taking.value = undefined;
  },
  { capture: true },
);
</script>

<template>
  <ul class="divide-y divide-default pt-1">
    <li
      v-for="shortcutRow in shortcutRows"
      :key="`${shortcutRow.command.id} ${shortcutRow.position}`"
      class="flex h-10.5 items-center gap-2.5"
    >
      <UIcon class="size-4 shrink-0 text-dimmed" :name="shortcutRow.command.icon" />
      <span v-if="shortcutRow.pageTitle" class="text-dimmed">{{ shortcutRow.pageTitle }}:</span>
      <span class="min-w-0 flex-1 truncate font-medium text-highlighted">
        {{ shortcutRow.command.label }}
      </span>
      <span v-if="isTaking(shortcutRow)" class="text-12 text-error">{{ refusal }}</span>
      <UButton class="w-40 justify-center" size="sm" @click="take(shortcutRow)">
        <template v-if="isTaking(shortcutRow)">Press the keys…</template>
        <template v-else-if="shortcutRow.keys">
          <UKbd v-for="key in shortcutRow.keys.split('_')" :key="key" :value="key" />
        </template>
        <span v-else class="text-dimmed">Set keys</span>
      </UButton>
      <UButton
        aria-label="Back to PMT's own keys"
        :disabled="!(shortcutRow.command.id in changed)"
        icon="i-lucide-rotate-ccw"
        size="xs"
        title="Back to PMT's own keys"
        variant="ghost"
        @click="resetShortcuts(shortcutRow.command)"
      />
    </li>
  </ul>
</template>
