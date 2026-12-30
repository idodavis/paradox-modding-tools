<!--
  The keyboard shortcuts of every command that has one, and the editor's own keys. A click on a command's shortcut
  records new keys for it.
-->
<script setup lang="ts">
import { useEventListener } from "@vueuse/core";
import { computed, shallowRef } from "vue";

import {
  COMMANDS,
  findBinding,
  joinShortcut,
  listBindings,
  listDefaultBindings,
  listPressedKeys,
  writeBinding,
  type Command,
} from "@/app/commands";
import { SETTING_ROWS } from "@/components/SettingsSection.vue";

/** MODIFIERS holds the keys that cannot be a shortcut alone. */
const MODIFIERS = new Set(["Control", "Shift", "Alt", "Meta"]);
/** EDITOR_KEYS holds the keys Monaco binds in the editor and PMT teaches. They cannot be changed. */
const EDITOR_KEYS = [
  { label: "Go to definition", kbds: ["F12"] },
  { label: "Peek definition", kbds: ["alt", "F12"] },
  { label: "Peek references", kbds: ["shift", "F12"] },
  { label: "Rename", kbds: ["F2"] },
  { label: "Suggest", kbds: ["meta", "Space"] },
  { label: "Quick fix", kbds: ["meta", "."] },
];

const { getKbdKey } = useKbd();
const recording = shallowRef<{ command: Command; slot: number }>();
const refused = shallowRef<{ command: Command; slot: number; reason: string }>();

/** One row per shortcut of every command. */
const rows = computed(() =>
  COMMANDS.flatMap((command) => {
    const bindings = listBindings(command);

    return listDefaultBindings(command).map((own, slot) => ({
      command,
      slot,
      kbds: bindings[slot] ?? own,
      own,
      changed: joinShortcut(bindings[slot] ?? own) !== joinShortcut(own),
    }));
  }),
);

useEventListener(window, "keydown", captureKeys, { capture: true });

/** isRecording reports whether the given shortcut of a command is taking new keys. */
function isRecording(command: Command, slot: number): boolean {
  return recording.value?.command === command && recording.value.slot === slot;
}

/** record makes the given shortcut of a command take the next keys pressed. */
function record(command: Command, slot: number): void {
  recording.value = { command, slot };
  refused.value = undefined;
}

/** captureKeys gives the shortcut taking new keys the ones pressed, before any shortcut runs. */
function captureKeys(event: KeyboardEvent): void {
  const target = recording.value;
  if (!target) return;
  event.preventDefault();
  event.stopImmediatePropagation();
  if (event.key === "Escape") {
    recording.value = undefined;

    return;
  }

  if (MODIFIERS.has(event.key)) return;
  const kbds = listPressedKeys(event);
  const holder = findBinding(kbds);
  recording.value = undefined;
  if (holder && holder !== target.command) {
    const reason = `${kbds.map(getKbdKey).join(" ")} already runs ${holder.label}`;
    refused.value = { command: target.command, slot: target.slot, reason };

    return;
  }

  writeBinding(target.command, target.slot, kbds);
}
</script>

<template>
  <div :class="SETTING_ROWS">
    <div v-for="row in rows" :key="`${row.command.id}:${row.slot}`" class="flex flex-col gap-1">
      <div class="flex items-center gap-2.5 text-13">
        <UIcon
          v-if="row.command.icon"
          :name="row.command.icon"
          class="size-4 shrink-0 text-dimmed"
        />
        <span v-if="row.command.prefix" class="text-dimmed">{{ row.command.prefix }}</span>
        <span class="min-w-0 grow truncate">{{ row.command.label }}</span>
        <UButton
          variant="outline"
          size="sm"
          class="min-w-36 justify-center"
          :aria-label="`Change the shortcut of ${row.command.label}`"
          @click="record(row.command, row.slot)"
        >
          <span v-if="isRecording(row.command, row.slot)" class="text-12 text-dimmed"
            >Press the keys…</span
          >
          <span v-else class="flex gap-0.5">
            <UKbd v-for="(key, index) in row.kbds" :key="index" :value="key" />
          </span>
        </UButton>
        <UTooltip text="Back to" :kbds="row.own" :disabled="!row.changed">
          <UButton
            icon="i-lucide-rotate-ccw"
            variant="ghost"
            size="sm"
            square
            :disabled="!row.changed"
            :aria-label="`Put back the shortcut of ${row.command.label}`"
            @click="writeBinding(row.command, row.slot)"
          />
        </UTooltip>
      </div>
      <p
        v-if="refused?.command === row.command && refused.slot === row.slot"
        class="text-end text-12 text-warning"
      >
        {{ refused.reason }}
      </p>
    </div>
    <div class="flex flex-col gap-0.5">
      <h3 class="text-13 font-semibold">Editor</h3>
      <p class="text-12 text-dimmed">The editor's own keys, which stay as they are.</p>
    </div>
    <div v-for="row in EDITOR_KEYS" :key="row.label" class="flex items-center gap-2.5 text-13">
      <span class="min-w-0 grow truncate">{{ row.label }}</span>
      <span class="flex min-w-36 justify-center gap-0.5">
        <UKbd v-for="(key, index) in row.kbds" :key="index" :value="key" />
      </span>
      <span class="size-8 shrink-0" />
    </div>
  </div>
</template>
