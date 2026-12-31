<script setup lang="ts">
import InstallPicker from "./InstallPicker.vue";

const { gameId } = defineProps<{ gameId: string }>();
const open = defineModel<boolean>("open", { required: true });
/** The id of the picked install. */
const installId = defineModel<string>("installId", { required: true });
</script>

<template>
  <UModal v-model:open="open" title="Game Installs" :ui="{ content: 'sm:max-w-4xl' }">
    <template #body>
      <InstallPicker v-model="installId" :game-id="gameId" />
    </template>
    <template #footer="{ close }">
      <span class="grow" />
      <UButton label="Done" color="primary" variant="solid" @click="close" />
    </template>
  </UModal>
</template>
