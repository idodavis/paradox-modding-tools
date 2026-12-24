<script setup lang="ts">
import { useEventListener } from "@vueuse/core";
import { computed, shallowRef } from "vue";

import { describeShortcut, findCommandPage, toShortcut } from "@/app/commands";
import type { Command } from "@/app/commands";
import { findPage } from "@/app/pages";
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
    const pageTitle = findPage(findCommandPage(command))?.title ?? "";

    return (shortcuts.length > 0 ? shortcuts : [""]).map((keys, position) => ({
      command,
      pageTitle,
      keys,
      position,
      shortcuts,
    }));
  }),
);

// The shortcut that takes the next keys pressed, and the one whose keys pressed were refused, with
// why. Each is held shallowly, so that its command is the table's own row and equal to it.
const taking = shallowRef<ShortcutRow>();
const refused = shallowRef<{ shortcutRow: ShortcutRow; refusal: string }>();

function isRow(shortcutRow: ShortcutRow, other: ShortcutRow | undefined) {
  return other?.command === shortcutRow.command && other.position === shortcutRow.position;
}

function take(shortcutRow: ShortcutRow) {
  taking.value = shortcutRow;
  refused.value = undefined;
}

function resetShortcuts(command: Command) {
  changed.value = Object.fromEntries(
    Object.entries(changed.value).filter(([id]) => id !== command.id),
  );
}

// Escape keeps the old keys and Backspace takes them off. Keys that another command has are
// refused, and the old keys stay; the refusal goes at Escape too. The rest of the frontend hears
// nothing of the keys taken here.
useEventListener(
  window,
  "keydown",
  (event) => {
    const keys = toShortcut(event);
    const isLettingGo = keys === "escape" && refused.value !== undefined;
    if ((taking.value === undefined && !isLettingGo) || keys === "") {
      return;
    }

    event.preventDefault();
    event.stopPropagation();
    refused.value = undefined;
    if (taking.value === undefined) {
      return;
    }

    const shortcutRow = taking.value;
    const { command, position } = shortcutRow;
    const shortcuts = [...shortcutRow.shortcuts];
    const holder = commands.value.find((listed) => listed.shortcuts.includes(keys))?.command;
    taking.value = undefined;

    if (keys === "backspace") {
      shortcuts.splice(position, 1);
    } else if (holder !== undefined && holder !== command) {
      refused.value = {
        shortcutRow,
        refusal: `${describeShortcut(keys)} already runs ${holder.label}`,
      };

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
  },
  { capture: true },
);
</script>

<template>
  <ul class="divide-y divide-default pt-1">
    <li
      v-for="shortcutRow in shortcutRows"
      :key="`${shortcutRow.command.id} ${shortcutRow.position}`"
      class="py-1.5"
    >
      <div class="flex h-7.5 items-center gap-2.5">
        <UIcon class="size-4 shrink-0 text-dimmed" :name="shortcutRow.command.icon" />
        <span v-if="shortcutRow.pageTitle" class="text-dimmed">{{ shortcutRow.pageTitle }}:</span>
        <span class="min-w-0 flex-1 truncate text-highlighted">
          {{ shortcutRow.command.label }}
        </span>
        <UButton class="w-40 justify-center" size="sm" @click="take(shortcutRow)">
          <span v-if="isRow(shortcutRow, taking)" class="font-normal text-toned">
            Press the keys…
          </span>
          <UKbd v-else-if="shortcutRow.keys" :value="describeShortcut(shortcutRow.keys)" />
          <span v-else class="text-dimmed">Set keys</span>
        </UButton>
        <UButton
          aria-label="Back to PMT's own keys"
          :class="{ invisible: !(shortcutRow.command.id in changed) }"
          icon="i-lucide-history"
          size="xs"
          square
          title="Back to PMT's own keys"
          variant="ghost"
          @click="resetShortcuts(shortcutRow.command)"
        />
      </div>
      <p
        v-if="isRow(shortcutRow, refused?.shortcutRow)"
        class="pe-8.5 text-right text-12 text-warning"
      >
        {{ refused?.refusal }}
      </p>
    </li>
  </ul>
</template>
