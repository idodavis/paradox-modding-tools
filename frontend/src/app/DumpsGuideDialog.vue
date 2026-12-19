<script setup lang="ts">
import { computed } from "vue";

import { useCommands } from "@/app/useCommands";

const emit = defineEmits<{ close: [] }>();

// What the user does to have the game write its dumps. A step ends with what is typed in the
// game's console, where something is.
const GUIDE_STEPS = [
  {
    title: "Launch the game from PMT",
    typed: [],
    text: "PMT starts it in debug mode, which the console needs.",
    hasLaunch: true,
  },
  {
    title: "Start or load a game",
    typed: [],
    text: "The console opens in a game, not in the main menu.",
    hasLaunch: false,
  },
  {
    title: "Open the console and type",
    typed: ["script_docs", "dump_data_types"],
    text: "The console's key is ` or ~, by keyboard layout. Neither prints anything, which is as it should be.",
    hasLaunch: false,
  },
  {
    title: "Quit the game",
    typed: [],
    text: "PMT sees the new files and offers to read them.",
    hasLaunch: false,
  },
];

const GUIDE_COLUMNS = [
  {
    heading: "With the game's documentation",
    icon: "i-lucide-check",
    iconClass: "text-success",
    lines: [
      "Completion that offers only the effects and triggers that fit the scope you are in",
      "Hover cards that say what a key is to the game, and which scope it acts on",
      "Findings for an effect or a trigger in the wrong scope",
      "Event targets with their prefixes, as culture: and title:",
    ],
  },
  {
    heading: "Works without it",
    icon: "i-lucide-dot",
    iconClass: "text-dimmed",
    lines: [
      "Go to definition, find references and rename",
      "Health: conflicts, load order and references to nothing",
      "Localization coverage",
      "Almanac",
    ],
  },
];

const { facts, commands, runCommand } = useCommands();
const launch = computed(() =>
  commands.value.find((listed) => listed.command.id === "workspace.launch"),
);
const gameName = computed(() => facts.value.install?.name ?? "The game");
const dumpsLabel = computed(() => facts.value.openWorkspace?.dumpsLabel);
</script>

<template>
  <UModal
    :description="`${gameName} writes a list of every effect, trigger and scope type it has when its console is told to. PMT reads it for completion, hover cards and Health's checks.`"
    title="Get the game's documentation"
    :ui="{ content: 'sm:max-w-2xl', footer: 'justify-end' }"
  >
    <template #body>
      <div class="flex flex-col gap-5 text-13">
        <p v-if="dumpsLabel?.label" class="rounded-tile bg-muted p-3 text-toned ring ring-default">
          <span class="text-highlighted">{{ dumpsLabel.label }}.</span> {{ dumpsLabel.sentence }}
        </p>

        <ol class="flex flex-col gap-3">
          <li
            v-for="(guideStep, position) in GUIDE_STEPS"
            :key="guideStep.title"
            class="flex items-start gap-3"
          >
            <span
              class="flex size-5 shrink-0 items-center justify-center rounded-full bg-accented text-11 text-highlighted"
            >
              {{ position + 1 }}
            </span>
            <div class="flex min-w-0 flex-1 flex-col gap-0.5">
              <p class="text-highlighted">
                {{ guideStep.title }}
                <template v-for="(typed, typedPosition) in guideStep.typed" :key="typed">
                  {{ typedPosition > 0 ? ", then " : "" }}
                  <code class="rounded-sm bg-muted px-1.5 py-0.5 font-mono text-12">{{
                    typed
                  }}</code>
                </template>
              </p>
              <p class="text-toned">{{ guideStep.text }}</p>
            </div>
            <UButton
              v-if="guideStep.hasLaunch"
              color="primary"
              :disabled="launch?.failure !== ''"
              icon="i-lucide-play"
              label="Launch"
              :title="launch?.failure"
              variant="solid"
              @click="runCommand('workspace.launch')"
            />
          </li>
        </ol>

        <div class="grid grid-cols-2 gap-4">
          <section
            v-for="guideColumn in GUIDE_COLUMNS"
            :key="guideColumn.heading"
            class="flex flex-col gap-1"
          >
            <h3 class="text-highlighted">{{ guideColumn.heading }}</h3>
            <p
              v-for="line in guideColumn.lines"
              :key="line"
              class="flex items-start gap-2 text-toned"
            >
              <UIcon
                class="mt-0.5 size-3.5 shrink-0"
                :class="guideColumn.iconClass"
                :name="guideColumn.icon"
              />
              {{ line }}
            </p>
          </section>
        </div>
      </div>
    </template>
    <template #footer>
      <UButton label="Close" @click="emit('close')" />
    </template>
  </UModal>
</template>
