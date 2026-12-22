<script setup lang="ts">
import { useQuery } from "@pinia/colada";
import { computed, ref, watch } from "vue";

import { useInstalls } from "@/app/useInstalls";
import { useOpenedWorkspace } from "@/app/useOpenedWorkspace";
import ColorPicker from "@/components/ColorPicker.vue";
import InstallPicker from "@/components/InstallPicker.vue";
import { pickPath } from "@/lib/dialog";
import { ORIGIN_AGENT_FOLDER } from "@/lib/origin";
import { useAutosave } from "@/lib/useAutosave";
import { gamesQuery, useSaveWorkspace } from "@/queries/workspace";
import type { Range } from "@internal/jomini";
import type { Workspace } from "@services/workspace";

import SettingsRow from "./SettingsRow.vue";

const {
  workspace,
  workspaceRow,
  label,
  description = "",
  labelRanges = [],
  descriptionRanges = [],
} = defineProps<{
  /** The record of the open workspace. */
  workspace: Workspace;
  /** What of the record is set here. */
  workspaceRow: "name" | "install" | "agentFolder";
  label: string;
  /** What a search found the row by, and "" on the workspace's page, where a path stands there. */
  description?: string;
  /** Where a search fits the label. */
  labelRanges?: Range[];
  /** Where a search fits the description. */
  descriptionRanges?: Range[];
}>();

const { mutate: saveWorkspace } = useSaveWorkspace();
const { openWorkspace, describeOrigin } = useOpenedWorkspace();

// The record is saved whole, with what the user changed of it.
function save(changed: Partial<Workspace>) {
  saveWorkspace({ ...workspace, ...changed });
}

// The name is the row's own while the user types it, and a name given elsewhere takes its place.
const name = ref(workspace.name);

watch(
  () => workspace.name,
  (newName) => (name.value = newName),
);
useAutosave(
  name,
  (newName) => {
    if (newName !== workspace.name) {
      save({ name: newName });
    }
  },
  400,
);

// The install is picked among those of the workspace's game that PMT has.
const { data: games } = useQuery(gamesQuery);
const { listGameInstalls, saveInstall, removeInstall } = useInstalls();
const game = computed(() => games.value?.find((other) => other.id === workspace.game));
const gameInstalls = computed(() => listGameInstalls(workspace.game));
const install = computed(() =>
  gameInstalls.value.find((other) => other.id === workspace.installId),
);

async function changeAgentFolder() {
  const agentFolder = await pickPath("folder", "The agent folder", workspace.agentFolder);
  if (agentFolder !== "") {
    save({ agentFolder });
  }
}

const shownLabel = computed(() => {
  if (workspaceRow !== "install") {
    return label;
  }
  if (!install.value) {
    return `${label}: none`;
  }

  return [`${label}:`, game.value?.name, install.value.version].filter(Boolean).join(" ");
});
const path = computed(() => {
  if (workspaceRow === "name") {
    return "";
  }

  return workspaceRow === "install" ? (install.value?.folder ?? "") : workspace.agentFolder;
});
</script>

<template>
  <SettingsRow
    :description="description || path"
    :description-ranges="descriptionRanges"
    :is-path="description === ''"
    :label="shownLabel"
    :label-ranges="labelRanges"
  >
    <UInput v-if="workspaceRow === 'name'" v-model="name" class="w-65" size="sm" />
    <UPopover v-else-if="workspaceRow === 'install'" :content="{ align: 'end' }">
      <UButton :disabled="game === undefined" label="Change…" size="sm" />
      <template #content>
        <InstallPicker
          v-if="game"
          can-pick
          class="w-128 p-3"
          :game="game"
          :installs="gameInstalls"
          :model-value="workspace.installId"
          :open-workspace="openWorkspace"
          @remove="removeInstall"
          @save="saveInstall"
          @update:model-value="save({ installId: $event })"
        />
      </template>
    </UPopover>
    <template v-else>
      <UPopover :content="{ align: 'end' }">
        <button
          aria-label="Its color in the explorer"
          class="size-4.5 rounded-chip ring ring-accented"
          :style="{ background: describeOrigin(ORIGIN_AGENT_FOLDER).color }"
          title="Its color in the explorer"
          type="button"
        />
        <template #content>
          <ColorPicker
            heading="Color of the agent folder"
            :model-value="workspace.agentFolderColor"
            @update:model-value="save({ agentFolderColor: $event })"
          />
        </template>
      </UPopover>
      <UButton label="Change…" size="sm" @click="changeAgentFolder" />
    </template>
  </SettingsRow>
</template>
