<script setup lang="ts">
import { useEventListener } from "@vueuse/core";
import { computed, shallowRef } from "vue";

import {
  EDITOR_KEYS,
  findByShortcut,
  hasChangedShortcut,
  joinShortcut,
  listDefaultShortcuts,
  listPressedKeys,
  listShortcuts,
  writeShortcuts,
  type Command,
} from "@/app/commands";

const { command } = defineProps<{ command: Command }>();

const MODIFIERS = new Set(["Control", "Shift", "Alt", "Meta"]);

const { getKbdKey } = useKbd();
const shortcuts = computed(() => listShortcuts(command));
const isChanged = computed(() => hasChangedShortcut(command));

// The position of the shortcut that takes the next keys pressed.
const recording = shallowRef<number>();
const refusal = shallowRef("");

// Before any shortcut runs, and before Escape closes Settings.
useEventListener(window, "keydown", captureKeys, { capture: true });

function record(position?: number): void {
  recording.value = position;
  refusal.value = "";
}

function captureKeys(event: KeyboardEvent): void {
  const position = recording.value;
  if (position === undefined) return;
  event.preventDefault();
  event.stopImmediatePropagation();
  if (MODIFIERS.has(event.key)) return;
  if (event.key !== "Escape") {
    const kbds = listPressedKeys(event);
    refusal.value = refuse(kbds);
    if (refusal.value) return;
    writeShortcuts(command, shortcuts.value.toSpliced(position, 1, kbds));
  }

  record();
}

/** Returns why keys cannot be the shortcut, or "" where they can. */
function refuse(kbds: string[]): string {
  const keys = kbds.map(getKbdKey).join(" ");
  if (!kbds.includes("meta") && !kbds.includes("alt") && !/^F\d+$/.test(kbds.at(-1) ?? ""))
    return `${keys} needs Ctrl or Alt with it`;
  const taken = EDITOR_KEYS.find((row) => joinShortcut(row.kbds) === joinShortcut(kbds));
  if (taken) return `${keys} is the editor's own: ${taken.label}`;
  const holder = findByShortcut(kbds);

  return holder && holder.id !== command.id ? `${keys} already runs ${holder.label}` : "";
}
</script>

<template>
  <div class="relative grid grid-cols-[minmax(0,1fr)_auto] items-center gap-1">
    <span
      v-if="isChanged"
      class="absolute -start-3.5 size-1.5 rounded-full bg-primary"
      title="Changed by you"
    />
    <UFormField
      class="px-0"
      orientation="horizontal"
      :error="refusal || false"
      :ui="{ container: 'flex flex-col items-end', error: 'text-warning' }"
    >
      <template #label>
        <span class="flex items-center gap-2.5">
          <UIcon v-if="command.icon" :name="command.icon" class="size-4 shrink-0 text-dimmed" />
          <span v-if="command.prefix" class="text-dimmed">{{ command.prefix }}</span>
          {{ command.label }}
        </span>
      </template>
      <span class="flex gap-1.5" @focusout="record()">
        <UButton
          v-for="(kbds, position) in shortcuts"
          :key="position"
          variant="outline"
          size="sm"
          class="min-w-32 justify-center"
          :aria-label="`Change the shortcut of ${command.label}`"
          @click="record(position)"
        >
          <span v-if="recording === position" class="text-12 text-dimmed">Press the keys…</span>
          <span v-else-if="kbds.length" class="flex gap-0.5">
            <UKbd v-for="kbd in kbds" :key="kbd" :value="kbd" />
          </span>
          <span v-else class="text-12 text-dimmed">None</span>
        </UButton>
      </span>
    </UFormField>
    <UTooltip text="Back to PMT's own keys">
      <UButton
        icon="i-lucide-rotate-ccw"
        variant="ghost"
        size="sm"
        square
        :class="!isChanged && 'invisible'"
        :aria-label="`Put back the shortcut of ${command.label}`"
        @click="writeShortcuts(command, listDefaultShortcuts(command))"
      />
    </UTooltip>
  </div>
</template>
