<script setup lang="ts">
import { useQuery } from "@pinia/colada";
import { computed } from "vue";

import { gamesQuery } from "@/queries/workspace";
import { gameIcon } from "@/stores/settings";

import InstallPicker from "./InstallPicker.vue";

const { gameId } = defineProps<{
  /** The id of the game whose tab is shown first, and whose install is picked. */
  gameId: string;
}>();
const open = defineModel<boolean>("open", { required: true });
/** The id of the picked install. Without it the dialog lists the installs and picks none. */
const installId = defineModel<string>("installId");

const { data: games } = useQuery(gamesQuery);
const tabs = computed(() =>
  (games.value ?? []).map(({ id, name }) => ({
    value: id,
    label: name,
    avatar: { src: gameIcon(id), alt: name },
  })),
);
</script>

<template>
  <UModal v-model:open="open" title="Game Installs" :ui="{ content: 'sm:max-w-4xl' }">
    <template #body>
      <UTabs :default-value="gameId" :items="tabs" variant="link" :ui="{ content: 'pt-4' }">
        <template #content="{ item }">
          <InstallPicker
            :model-value="item.value === gameId ? installId : undefined"
            :game-id="item.value"
            @update:model-value="installId = $event"
          />
        </template>
      </UTabs>
    </template>
    <template #footer="{ close }">
      <span class="grow" />
      <UButton label="Done" color="primary" variant="solid" @click="close" />
    </template>
  </UModal>
</template>
