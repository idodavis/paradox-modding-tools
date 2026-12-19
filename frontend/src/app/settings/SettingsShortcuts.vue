<script setup lang="ts">
import { useEventListener } from "@vueuse/core";
import { ref, shallowRef } from "vue";

import { COMMANDS, findShortcutCommand, listShortcuts, writeShortcut } from "@/app/commands";
import type { Command } from "@/app/commands";

/** The shortcuts the user changed, by a command's id. */
const changed = defineModel<Record<string, string[]>>({ required: true });

// The shortcut that takes the next keys pressed, by its command and its place among that
// command's two, with why the last keys pressed were refused. It is held shallowly, so that its
// command is the table's own row and equal to it.
const taking = shallowRef<{ command: Command; position: number }>();
const refusal = ref("");

/** Returns a command's shortcuts, with an empty one to set where it has fewer than two. */
function listSlots(command: Command) {
  const shortcuts = listShortcuts(command, changed.value);

  return shortcuts.length < 2 ? [...shortcuts, ""] : shortcuts;
}

function take(command: Command, position: number) {
  taking.value = { command, position };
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
    const shortcuts = [...listShortcuts(command, changed.value)];
    const holder = findShortcutCommand(keys, changed.value);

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
  <ul class="divide-y divide-default">
    <li v-for="command in COMMANDS" :key="command.id" class="flex items-center gap-2 py-1.5">
      <UIcon class="size-4 shrink-0 text-dimmed" :name="command.icon" />
      <span class="min-w-0 flex-1 truncate">{{ command.label }}</span>
      <span v-if="taking?.command === command" class="text-12 text-error">{{ refusal }}</span>
      <UButton
        v-for="(keys, position) in listSlots(command)"
        :key="position"
        size="sm"
        @click="take(command, position)"
      >
        <template v-if="taking?.command === command && taking.position === position">
          Press the keys…
        </template>
        <template v-else-if="keys">
          <UKbd v-for="key in keys.split('_')" :key="key" :value="key" />
        </template>
        <span v-else class="text-dimmed">Set keys</span>
      </UButton>
      <UButton
        aria-label="Back to PMT's own keys"
        :disabled="!(command.id in changed)"
        icon="i-lucide-undo-2"
        size="xs"
        title="Back to PMT's own keys"
        variant="ghost"
        @click="resetShortcuts(command)"
      />
    </li>
  </ul>
</template>
