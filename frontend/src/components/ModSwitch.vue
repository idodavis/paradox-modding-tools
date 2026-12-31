<script setup lang="ts">
import { useMutation } from "@pinia/colada";
import { computed } from "vue";

import { useWorkspaceStore } from "@/stores/workspace";

const { origin } = defineProps<{
  /** The id of a mod of the open workspace. */
  origin: string;
}>();

const workspace = useWorkspaceStore();
const isDisabled = computed(() => workspace.isDisabled(origin));
const { mutate: turn, isLoading } = useMutation({
  mutation: (isEnabled: boolean) =>
    workspace.updateMod(workspace.activeId(), origin, { disabled: !isEnabled }),
});
</script>

<template>
  <UTooltip :text="isDisabled ? 'Enable' : 'Disable'">
    <span class="inline-flex" @click.stop>
      <USwitch
        :model-value="!isDisabled"
        :disabled="isLoading"
        size="sm"
        :aria-label="`${isDisabled ? 'Enable' : 'Disable'} ${workspace.originName(origin)}`"
        @update:model-value="turn"
      />
    </span>
  </UTooltip>
</template>
