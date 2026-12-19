<script setup lang="ts">
import { useQuery } from "@pinia/colada";
import { computed, ref } from "vue";

import OriginPicture from "@/components/OriginPicture.vue";
import { findGameIcon } from "@/lib/game";
import { gamesQuery } from "@/queries/workspace";
import { ID } from "@internal/install";

const { game = ID.$zero, modName = "" } = defineProps<{
  /** The id of the game shown first, and "" for the first of the games. */
  game?: ID;
  /** The name of the user's mod, and "" where it has none yet. */
  modName?: string;
}>();

const emit = defineEmits<{ close: [] }>();

const MOD_RULES = [
  "Mods load after the game, in the workspace's load order, from the top down.",
  "A mod's file at the same path as one of the game's replaces that whole file. Every definition in it is then the mod's to keep up to date when the game is patched.",
  "Where two files define the same key, its database decides which copy the game keeps. For most it is the last copy read, so a mod's copy wins where its file's name sorts after the others.",
];

const { data: games } = useQuery(gamesQuery);
const pickedGameId = ref(game);
const shownGame = computed(
  () => games.value?.find((other) => other.id === pickedGameId.value) ?? games.value?.at(0),
);
const example = computed(() => shownGame.value?.example);
const shownModName = computed(() => modName.trim() || "Your mod");

// The mod changes the first of the game's three definitions, with the entry mode before its key
// where the game takes one, and adds one of its own.
const changedKey = computed(() => {
  const [first = ""] = example.value?.keys ?? [];

  return example.value?.entryMode ? `${example.value.entryMode}:${first}` : first;
});
const newKey = computed(() => `${shownModName.value.toLowerCase().replace(/\W+/g, "_")}_new`);
const winners = computed(() => [
  ...(example.value?.keys ?? []).map((key, position) => ({ key, isMods: position === 0 })),
  { key: newKey.value, isMods: true },
]);
</script>

<template>
  <UModal
    :description="`How ${shownGame?.name ?? 'the game'} reads a mod beside its own files, with ${example?.folder ?? 'one folder'} as the example.`"
    title="How a mod works"
    :ui="{ content: 'sm:max-w-4xl', footer: 'justify-end' }"
  >
    <template #body>
      <div class="flex flex-col gap-5">
        <div class="flex gap-1">
          <UButton
            v-for="other in games"
            :key="other.id"
            :class="other.id === shownGame?.id ? 'bg-accented text-highlighted' : ''"
            :label="other.shortName"
            size="sm"
            variant="ghost"
            @click="pickedGameId = other.id"
          >
            <template #leading>
              <img alt="" class="size-4" :src="findGameIcon(other.id)" />
            </template>
          </UButton>
        </div>

        <div class="grid grid-cols-3 gap-3">
          <section class="flex min-w-0 flex-col gap-2 rounded-tile bg-muted p-3 ring ring-default">
            <h3 class="flex items-center gap-2 text-13 text-highlighted">
              <OriginPicture color="var(--game)" name="The game's files" size="sm" />
              <UIcon class="ml-auto size-3.5 shrink-0 text-dimmed" name="i-lucide-lock" />
            </h3>
            <span class="truncate font-mono text-12 text-dimmed">{{ example?.folder }}</span>
            <UBadge
              v-for="key in example?.keys ?? []"
              :key="key"
              class="self-start font-mono"
              :label="key"
            />
          </section>
          <section class="flex min-w-0 flex-col gap-2 rounded-tile bg-muted p-3 ring ring-default">
            <h3 class="flex items-center gap-2 text-13 text-highlighted">
              <OriginPicture class="flex-1" color="o1" :name="shownModName" size="sm" />
              <span class="shrink-0 text-12 text-dimmed">loads after the game</span>
            </h3>
            <span class="truncate font-mono text-12 text-dimmed">{{ example?.folder }}</span>
            <span class="flex min-w-0 items-center gap-2 text-12 text-dimmed">
              <UBadge class="min-w-0 font-mono" :label="changedKey" :title="changedKey" />
              <span class="shrink-0">changed</span>
            </span>
            <span class="flex min-w-0 items-center gap-2 text-12 text-dimmed">
              <UBadge class="min-w-0 font-mono" :label="newKey" :title="newKey" />
              <span class="shrink-0">new</span>
            </span>
            <span v-if="example?.entryMode" class="text-12 text-dimmed">
              With {{ example.entryMode }}: before its key, the mod's definition replaces the
              game's.
            </span>
          </section>
          <section
            class="flex min-w-0 flex-col gap-2 rounded-tile bg-elevated p-3 ring ring-accented"
          >
            <h3 class="text-13 text-highlighted">What the game uses</h3>
            <span class="text-12 text-dimmed">One copy of each definition</span>
            <span
              v-for="winner in winners"
              :key="winner.key"
              class="flex min-w-0 items-center gap-2"
            >
              <span class="min-w-0 flex-1 truncate font-mono text-12" :title="winner.key">
                {{ winner.key }}
              </span>
              <UBadge
                :color="winner.isMods ? 'primary' : 'neutral'"
                :label="winner.isMods ? shownModName : (shownGame?.shortName ?? '')"
              />
            </span>
          </section>
        </div>

        <ol class="flex flex-col gap-2.5">
          <li
            v-for="(modRule, position) in MOD_RULES"
            :key="modRule"
            class="flex items-start gap-2.5 text-13 text-toned"
          >
            <span
              class="flex size-5 shrink-0 items-center justify-center rounded-full bg-accented text-11 text-highlighted"
            >
              {{ position + 1 }}
            </span>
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
