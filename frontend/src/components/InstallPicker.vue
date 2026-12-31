<script setup lang="ts">
import type { DropdownMenuItem } from "@nuxt/ui";
import { useMutation, useQuery } from "@pinia/colada";
import { computed, shallowRef } from "vue";

import { confirm } from "@/lib/feedback";
import { describeLexicon, describeScan, list } from "@/lib/format";
import { readyInstallsQuery, stateQuery, workspacesQuery } from "@/queries/workspace";
import type { Install } from "@services/workspace/models";
import * as workspace from "@services/workspace/service";

import FileSelector, { pickPath } from "./FileSelector.vue";
import GameInstalls from "./GameInstalls.vue";
import InstallVersion from "./InstallVersion.vue";

const { gameId } = defineProps<{ gameId: string }>();
/** The id of the picked install. Without it the installs are listed and none is picked. */
const installId = defineModel<string>();
const isPicking = computed(() => installId.value !== undefined);

const { data: ready } = useQuery(readyInstallsQuery);
const { data: state } = useQuery(stateQuery);
const { data: workspaces } = useQuery(workspacesQuery);

const folder = shallowRef("");
const title = shallowRef("");
const version = shallowRef("");
const { mutate: addInstall, isLoading: isAdding } = useMutation({
  mutation: (install: { path: string; name: string; version: string }) =>
    workspace.AddInstall(gameId, install.path, install.name, install.version),
  onSuccess: (install) => {
    if (isPicking.value) installId.value = install.id;
    folder.value = "";
    title.value = "";
    version.value = "";
  },
});

const { mutate: deleteInstall } = useMutation({
  mutation: (id: string) => workspace.DeleteInstall(id),
});
const { mutate: updateInstall } = useMutation({
  mutation: async (install: Install) => {
    const path = await pickPath(install.path, {
      CanChooseFiles: false,
      CanChooseDirectories: true,
    });
    if (path) await workspace.UpdateInstall(install.id, path);
  },
});
const { mutate: setVersion } = useMutation({
  mutation: ({ id, typed }: { id: string; typed: string }) =>
    workspace.SetInstallVersion(id, typed.trim()),
});

/** Returns when an install was scanned, and what it declares if it is the open workspace's, the only one known. */
function describeContents(install: Install): string {
  const scan = describeScan(install.scannedAt);
  if (!state.value?.open || state.value.install.id !== install.id) return scan;

  return `${scan}, ${describeLexicon(state.value)}`;
}

function describeMenu(install: Install): DropdownMenuItem[] {
  const users = (workspaces.value ?? []).filter(({ record }) => record.install === install.id);

  return [
    {
      label: "Change folder…",
      icon: "i-lucide-folder",
      onSelect: () => updateInstall(install),
    },
    {
      label: "Remove from PMT…",
      description: users.length ? `Used by ${list(users.map(({ record }) => record.name))}` : "",
      icon: "i-lucide-trash-2",
      color: "error",
      disabled: users.length > 0,
      onSelect: () => void removeInstall(install.id),
    },
  ];
}

async function removeInstall(id: string): Promise<void> {
  const confirmed = await confirm.open({
    title: "Remove this install?",
    body: "PMT forgets the install and its caches. The game's files stay where they are.",
    confirm: "Remove install",
    destructive: true,
  });
  if (confirmed) deleteInstall(id);
}
</script>

<template>
  <GameInstalls v-slot="{ recorded, detected }" :game-id="gameId">
    <div class="grid grid-cols-2 gap-6">
      <div class="flex min-w-0 flex-col gap-2.5">
        <span class="text-12 font-medium text-toned">Added Installs</span>
        <URadioGroup
          v-if="recorded.length"
          v-model="installId"
          :items="recorded.map((install) => ({ value: install.id, install }))"
          variant="card"
          :disabled="!isPicking"
          class="w-full"
          :ui="{
            fieldset: 'w-full min-w-0',
            item: [
              'w-full min-w-0',
              !isPicking && 'cursor-default opacity-100 hover:bg-transparent',
            ],
            container: !isPicking && 'hidden',
            wrapper: ['min-w-0', !isPicking && 'ms-0'],
            label: !isPicking && 'cursor-default',
            description: !isPicking && 'cursor-default',
          }"
        >
          <template #label="{ item: { install } }">
            <span class="flex items-center gap-2">
              <span class="truncate text-13 font-medium">{{ install.name }}</span>
              <UBadge v-if="ready?.includes(install.id)" label="Cache ready" color="success" />
              <UBadge v-else label="Not scanned" />
              <span class="grow" />
              <span @click.prevent>
                <UDropdownMenu
                  :items="describeMenu(install)"
                  :ui="{
                    content: 'max-w-72',
                    item: 'has-data-[slot=itemDescription]:h-11',
                    itemDescription: 'text-12 text-dimmed',
                  }"
                >
                  <UButton
                    icon="i-lucide-ellipsis"
                    variant="ghost"
                    size="xs"
                    square
                    aria-label="More"
                  />
                </UDropdownMenu>
              </span>
            </span>
          </template>
          <template #description="{ item: { install } }">
            <span class="block truncate font-mono text-12 text-dimmed">{{ install.path }}</span>
            <span class="block text-12 text-toned">
              <InstallVersion :install="install" class="inline-block first-letter:uppercase" />,
              {{ describeContents(install) }}
            </span>
            <span v-if="!install.namesVersion" class="mt-1.5 block" @click.prevent>
              <UTooltip text="Used until the game's files name one">
                <UInput
                  :model-value="install.version"
                  placeholder="Version"
                  aria-label="Version"
                  size="xs"
                  class="w-32"
                  @change="
                    setVersion({ id: install.id, typed: ($event.target as HTMLInputElement).value })
                  "
                />
              </UTooltip>
            </span>
          </template>
        </URadioGroup>
        <p v-else class="text-12 text-dimmed">No installs added</p>
      </div>

      <div class="flex min-w-0 flex-col gap-2.5">
        <span class="text-12 font-medium text-toned">Add an Install</span>
        <div
          v-if="detected.length"
          class="flex flex-col gap-2 rounded-lg border border-default bg-muted px-3 py-2.5"
        >
          <span class="text-12 text-dimmed">Found on This Computer</span>
          <div v-for="install in detected" :key="install.path" class="flex items-center gap-2">
            <div class="flex min-w-0 grow flex-col gap-px">
              <span class="text-12 font-medium">
                {{ install.name }} <InstallVersion :install="install" />
              </span>
              <span class="truncate font-mono text-12 text-dimmed">{{ install.path }}</span>
            </div>
            <UButton label="Add" :loading="isAdding" @click="addInstall(install)" />
          </div>
        </div>
        <UFormField label="Another folder">
          <FileSelector v-model:path="folder" folder :filter="[]" />
        </UFormField>
        <UFormField label="Name">
          <UInput v-model="title" placeholder="Shown in the Library" class="w-full" />
        </UFormField>
        <UFormField label="Version">
          <UInput
            v-model="version"
            placeholder="Read from the game's files where they name it"
            class="w-full"
          />
        </UFormField>
        <div class="flex justify-end">
          <UButton
            label="Add install"
            icon="i-lucide-plus"
            :disabled="!folder"
            :loading="isAdding"
            @click="addInstall({ path: folder, name: title.trim(), version: version.trim() })"
          />
        </div>
      </div>
    </div>
  </GameInstalls>
</template>
