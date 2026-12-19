<script setup lang="ts">
import { useOverlay } from "@nuxt/ui/composables";
import { useQuery } from "@pinia/colada";
import { computed, ref } from "vue";
import { useRouter } from "vue-router";

import { NO_PAGE } from "@/app/router";
import ColorPicker from "@/components/ColorPicker.vue";
import ConfirmDialog from "@/components/ConfirmDialog.vue";
import PathPicker from "@/components/PathPicker.vue";
import { removeKept } from "@/lib/kept";
import { useAutosave } from "@/lib/useAutosave";
import { installsQuery, useDeleteWorkspace, useSaveWorkspace } from "@/queries/workspace";
import type { Workspace } from "@services/workspace";

const { workspace } = defineProps<{
  /** The record of the open workspace. */
  workspace: Workspace;
}>();

const emit = defineEmits<{
  /** The user removed the workspace. */
  removed: [];
}>();

const router = useRouter();
const { data: installs } = useQuery(installsQuery);
const { mutate: saveWorkspace } = useSaveWorkspace();
const { mutateAsync: deleteWorkspace } = useDeleteWorkspace();
const confirmDialog = useOverlay().create(ConfirmDialog);

// The record is saved whole, with what the user changed of it.
function save(changed: Partial<Workspace>) {
  saveWorkspace({ ...workspace, ...changed });
}

const name = ref(workspace.name);
useAutosave(name, (newName) => save({ name: newName }), 400);

const installChoices = computed(() =>
  (installs.value ?? [])
    .filter((install) => install.game === workspace.game)
    .map((install) => ({ label: `${install.name} ${install.version}`, value: install.id })),
);

async function remove() {
  const isConfirmed = await confirmDialog.open({
    title: `Remove ${workspace.name}?`,
    description:
      "PMT forgets the workspace and what it kept for it. The folders of its mods and its agent folder stay on disk.",
    confirmLabel: "Remove",
    isDestructive: true,
  });
  if (!isConfirmed) {
    return;
  }

  await deleteWorkspace(workspace.id);
  removeKept({ workspace: workspace.id });
  emit("removed");
  await router.push({ name: NO_PAGE, params: { address: [] } });
}
</script>

<template>
  <div class="flex flex-col">
    <label class="flex items-center gap-4 px-2 py-2.5">
      <span class="flex-1 text-highlighted">Name</span>
      <UInput v-model="name" class="w-56" />
    </label>
    <label class="flex items-center gap-4 px-2 py-2.5">
      <span class="flex-1">
        <span class="block text-highlighted">Install</span>
        <span class="block text-12 text-muted">
          The install of the game that this workspace's mods are read with. Add one in the Library.
        </span>
      </span>
      <USelect
        class="w-56"
        :items="installChoices"
        :model-value="workspace.installId"
        @update:model-value="save({ installId: $event })"
      />
    </label>
    <div class="flex items-center gap-4 px-2 py-2.5">
      <span class="flex-1">
        <span class="block text-highlighted">Agent folder</span>
        <span class="block text-12 text-muted">
          Where agents keep their plans and notes for this workspace. The game never reads it.
        </span>
      </span>
      <PathPicker
        class="max-w-80"
        :model-value="workspace.agentFolder"
        picked="folder"
        dialog-title="The agent folder"
        @update:model-value="save({ agentFolder: $event })"
      />
    </div>
    <div class="flex items-center gap-4 px-2 py-2.5">
      <span class="flex-1">
        <span class="block text-highlighted">Agent folder's color</span>
        <span class="block text-12 text-muted"
          >Marks the agent folder wherever mods are colored.</span
        >
      </span>
      <ColorPicker
        :model-value="workspace.agentFolderColor"
        @update:model-value="save({ agentFolderColor: $event })"
      />
    </div>
    <div class="flex items-center gap-4 px-2 py-2.5">
      <span class="flex-1">
        <span class="block text-highlighted">Remove this workspace</span>
        <span class="block text-12 text-muted">
          PMT forgets it. The folders of its mods stay on disk.
        </span>
      </span>
      <UButton color="error" label="Remove this workspace" variant="soft" @click="remove" />
    </div>
  </div>
</template>
