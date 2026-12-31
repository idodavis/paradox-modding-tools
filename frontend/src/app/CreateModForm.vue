<script setup lang="ts">
import { useMutation, useQuery } from "@pinia/colada";
import { computed, shallowRef } from "vue";

import ModForm from "@/components/ModForm.vue";
import { makeFields, toAddedMod, toNewMod } from "@/lib/modFields";
import { languagesQuery, modFoldersQuery } from "@/queries/workspace";
import { useWorkspaceStore } from "@/stores/workspace";
import * as workspace from "@services/workspace/service";

const emit = defineEmits<{ close: [] }>();

const store = useWorkspaceStore();
const installId = computed(() => store.active()?.record.install ?? "");
const game = computed(() => store.active()?.game);
const fields = shallowRef(makeFields(game.value));
/** The language's folder, or "" for the game's base language. */
const language = shallowRef("");
/** The workspace's mods, which the new one may need. */
const rows = computed(() =>
  store.listMods().map((mod) => ({ id: mod.id, name: store.originName(mod.id), mod })),
);
const newMod = computed(() => toNewMod(fields.value, language.value, rows.value));

const { data: languages } = useQuery(() => ({
  ...languagesQuery(installId.value),
  enabled: !!installId.value,
}));
const { data: folders } = useQuery(() => ({
  ...modFoldersQuery({ installId: installId.value, mods: [newMod.value] }),
  enabled: !!installId.value,
  placeholderData: (previous) => previous,
}));
const folder = computed(() => folders.value?.[0]);

const { mutate: create, isLoading: isCreating } = useMutation({
  mutation: () => workspace.AddMods(store.activeId(), [toAddedMod(undefined, newMod.value)]),
  onSuccess: () => emit("close"),
});
</script>

<template>
  <UModal
    title="Create a Mod"
    :ui="{ content: 'sm:max-w-2xl' }"
    @update:open="(open) => !open && emit('close')"
  >
    <template #body>
      <form id="create-mod" @submit.prevent="create()">
        <ModForm v-if="game" v-model="fields" :game="game" :folder="folder" :rows="rows">
          <UFormField label="Language">
            <USelect
              v-model="language"
              :items="languages ?? []"
              value-key="folder"
              placeholder="The game's base language"
              class="w-full"
            />
          </UFormField>
        </ModForm>
      </form>
    </template>
    <template #footer="{ close }">
      <span class="min-w-0 grow truncate font-mono text-12 text-dimmed">{{ folder?.path }}</span>
      <UButton label="Cancel" @click="close" />
      <UButton
        type="submit"
        form="create-mod"
        label="Create mod"
        color="primary"
        variant="solid"
        :disabled="!fields.name.trim() || !!folder?.error"
        :loading="isCreating"
      />
    </template>
  </UModal>
</template>
