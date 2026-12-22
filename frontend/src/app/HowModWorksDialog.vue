<script setup lang="ts">
import { useQuery } from "@pinia/colada";
import { computed } from "vue";

import { useOpenedWorkspace } from "@/app/useOpenedWorkspace";
import OriginPicture from "@/components/OriginPicture.vue";
import StepNumber from "@/components/StepNumber.vue";
import { gamesQuery } from "@/queries/workspace";
import { ID } from "@internal/install";

const { game = ID.$zero, modName = "" } = defineProps<{
  /** The id of the game shown, and "" for the first of the games. */
  game?: ID;
  /** The name of the user's mod, and "" for the open workspace's first. */
  modName?: string;
}>();

const emit = defineEmits<{ close: [] }>();

const MOD_RULES = [
  "Mods load after the game, in the workspace's load order, from the top down.",
  "A mod's file at the same path as one of the game's replaces that whole file. Every definition in it is then the mod's to keep up to date when the game is patched.",
  "Where two files define the same key, its database decides which copy the game keeps. For most it is the last copy read, so a mod's copy wins where its file's name sorts after the others.",
];

// The three panels are drawn alike, side by side and as tall as the tallest.
const PANEL_UI = { root: "min-w-0 flex-1 self-stretch", body: "flex h-full flex-col gap-2" };

const { ownMods } = useOpenedWorkspace();
const { data: games } = useQuery(gamesQuery);
const shownGame = computed(
  () => games.value?.find((other) => other.id === game) ?? games.value?.at(0),
);
const example = computed(() => shownGame.value?.example);
const shownModName = computed(() => modName.trim() || ownMods.value.at(0)?.name || "Your mod");

// The mod changes the first of the game's three definitions, with the entry mode before its key
// where the game takes one, and adds one of its own.
const changedKey = computed(() => {
  const [first = ""] = example.value?.keys ?? [];

  return example.value?.entryMode ? `${example.value.entryMode}:${first}` : first;
});
const newKey = computed(() => `${shownModName.value.toLowerCase().replace(/\W+/g, "_")}_new`);
const modKeys = computed(() => [
  { key: changedKey.value, change: "changed" },
  { key: newKey.value, change: "new" },
]);
const winners = computed(() => [
  ...(example.value?.keys ?? []).map((key, position) => ({ key, isMods: position === 0 })),
  { key: newKey.value, isMods: true },
]);
</script>

<template>
  <UModal
    :description="`How ${shownGame?.name ?? 'the game'} reads a mod beside its own files, with ${example?.folder ?? 'one folder'} as the example.`"
    title="How a mod works"
    :ui="{ content: 'sm:max-w-247', footer: 'justify-end' }"
  >
    <template #body>
      <div class="flex flex-col gap-5">
        <div class="flex items-center gap-2">
          <UCard :ui="PANEL_UI">
            <h3 class="flex items-center gap-2 text-13 font-semibold text-highlighted">
              <OriginPicture color="var(--game)" name="The game's files" size="sm" />
              <UIcon class="ml-auto size-3.5 shrink-0 text-dimmed" name="i-lucide-lock" />
            </h3>
            <span class="truncate font-mono text-12 text-dimmed">{{ example?.folder }}</span>
            <UBadge
              v-for="key in example?.keys ?? []"
              :key="key"
              class="h-auto self-start font-mono font-normal break-all"
            >
              {{ key }}
            </UBadge>
          </UCard>
          <UIcon class="size-4 shrink-0 text-dimmed" name="i-lucide-arrow-right" />
          <UCard :ui="PANEL_UI">
            <h3 class="flex items-center gap-2 text-13 font-semibold text-highlighted">
              <OriginPicture class="flex-1" color="o1" :name="shownModName" size="sm" />
              <span class="shrink-0 text-12 font-normal text-dimmed">loads after the game</span>
            </h3>
            <span class="truncate font-mono text-12 text-dimmed">{{ example?.folder }}</span>
            <span
              v-for="modKey in modKeys"
              :key="modKey.change"
              class="flex min-w-0 items-center gap-2 text-12 text-dimmed"
            >
              <UBadge class="h-auto min-w-0 font-mono font-normal break-all">
                {{ modKey.key }}
              </UBadge>
              <span class="shrink-0">{{ modKey.change }}</span>
            </span>
            <span v-if="example?.entryMode" class="text-12 text-dimmed">
              With {{ example.entryMode }}: before its key, the mod's definition replaces the
              game's.
            </span>
          </UCard>
          <UIcon class="size-4 shrink-0 text-dimmed" name="i-lucide-arrow-right" />
          <UCard :ui="PANEL_UI">
            <h3 class="text-13 font-semibold text-highlighted">What the game uses</h3>
            <span class="text-12 text-dimmed">One copy of each definition</span>
            <span
              v-for="winner in winners"
              :key="winner.key"
              class="flex min-w-0 items-center gap-2"
            >
              <span class="min-w-0 flex-1 font-mono text-12 break-all">{{ winner.key }}</span>
              <UBadge
                class="font-normal"
                :label="winner.isMods ? shownModName : (shownGame?.name ?? '')"
              />
            </span>
          </UCard>
        </div>

        <ol class="flex flex-col gap-2.5">
          <li
            v-for="(modRule, position) in MOD_RULES"
            :key="modRule"
            class="flex items-start gap-2.5 text-13 text-toned"
          >
            <StepNumber :step="position + 1" />
            {{ modRule }}
          </li>
        </ol>
      </div>
    </template>
    <template #footer>
      <UButton color="primary" label="Got it" variant="solid" @click="emit('close')" />
    </template>
  </UModal>
</template>
