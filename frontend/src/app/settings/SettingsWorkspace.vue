<script setup lang="ts">
import { useQuery } from "@pinia/colada";
import { computed, ref } from "vue";
import { useRouter } from "vue-router";

import { NO_PAGE } from "@/app/router";
import { useInstalls } from "@/app/useInstalls";
import { useWorkspaces } from "@/app/useWorkspaces";
import ColorPicker from "@/components/ColorPicker.vue";
import InstallPicker from "@/components/InstallPicker.vue";
import PathPicker from "@/components/PathPicker.vue";
import { useAutosave } from "@/lib/useAutosave";
import { gamesQuery, useSaveWorkspace } from "@/queries/workspace";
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
const { mutate: saveWorkspace } = useSaveWorkspace();
const { removeWorkspace } = useWorkspaces();

// The record is saved whole, with what the user changed of it.
function save(changed: Partial<Workspace>) {
  saveWorkspace({ ...workspace, ...changed });
}

const name = ref(workspace.name);
useAutosave(name, (newName) => save({ name: newName }), 400);

// The install is picked among those of the workspace's game that PMT has.
const { data: games } = useQuery(gamesQuery);
const { installsState, saveInstall, removeInstall } = useInstalls();
const game = computed(() => games.value?.find((other) => other.id === workspace.game));
const gameInstalls = computed(() =>
  (installsState.value.data ?? []).filter((install) => install.game === workspace.game),
);
const installLabel = computed(() => {
  const install = gameInstalls.value.find((other) => other.id === workspace.installId);

  return install === undefined ? "No install" : `${install.name} ${install.version}`;
});

async function remove() {
  if (await removeWorkspace(workspace)) {
    emit("removed");
    await router.push({ name: NO_PAGE, params: { address: [] } });
  }
}
</script>

<template>
  <div class="flex flex-col">
    <label class="flex items-center gap-4 px-2 py-2.5">
      <span class="flex-1 text-highlighted">Name</span>
      <UInput v-model="name" class="w-56" />
    </label>
    <div class="flex items-center gap-4 px-2 py-2.5">
      <span class="flex-1">
        <span class="block text-highlighted">Install</span>
        <span class="block text-12 text-muted">
          The install of the game that this workspace's mods are read with. Add one in the Library.
        </span>
      </span>
      <UPopover :content="{ align: 'end' }">
        <UButton
          class="max-w-56"
          :disabled="game === undefined"
          :label="installLabel"
          trailing-icon="i-lucide-chevron-down"
        />
        <template #content>
          <InstallPicker
            v-if="game"
            can-pick
            class="w-128 p-3"
            :game="game"
            :installs="gameInstalls"
            :model-value="workspace.installId"
            @remove="removeInstall"
            @save="saveInstall"
            @update:model-value="save({ installId: $event })"
          />
        </template>
      </UPopover>
    </div>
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
