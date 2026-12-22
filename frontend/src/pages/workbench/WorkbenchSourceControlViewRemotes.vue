<script setup lang="ts">
import { useQuery } from "@pinia/colada";
import { computed, ref } from "vue";

import { gitStatusQuery } from "@/queries/git";
import { Act } from "@services/git";
import type { Remote } from "@services/git";

import { useGitActs } from "./useGitActs";

const { folder, name } = defineProps<{
  /** The repository's folder. */
  folder: string;
  /** The name the repository goes by, its mods'. */
  name: string;
}>();

const { data: status } = useQuery(gitStatusQuery);
const { runAct, isRunning } = useGitActs();

const repository = computed(() =>
  status.value?.repositories.find((other) => other.folder === folder),
);
const remotes = computed(() => repository.value?.remotes ?? []);
// A branch with no remote to follow is published to the first one the repository gets.
const publishes = computed(() => remotes.value.length === 0 && repository.value?.headHash !== "");

// The form adds a remote, under git's own first name where the repository has none by it yet, or
// changes the address of the one that is edited.
const FIRST_NAME = "origin";
const form = ref(makeEmpty());
const editedName = ref("");
const saving = computed(() => {
  if (editedName.value !== "") {
    return { act: Act.ActSetRemote, label: "Save", iconName: "i-lucide-check" };
  }

  return publishes.value
    ? { act: Act.ActAddFirstRemote, label: "Save and publish", iconName: "i-lucide-plus" }
    : { act: Act.ActAddRemote, label: "Save", iconName: "i-lucide-plus" };
});

function makeEmpty(): Remote {
  const isTaken = (repository.value?.remotes ?? []).some((remote) => remote.name === FIRST_NAME);

  return { name: isTaken ? "" : FIRST_NAME, address: "" };
}

function edit(remote: Remote) {
  form.value = { ...remote };
  editedName.value = remote.name;
}

function stopEditing() {
  form.value = makeEmpty();
  editedName.value = "";
}

async function save() {
  const { name: remoteName, address } = form.value;

  if (await runAct(saving.value.act, folder, { name: remoteName.trim(), target: address.trim() })) {
    stopEditing();
  }
}

function remove(remote: Remote) {
  void runAct(Act.ActRemoveRemote, folder, { name: remote.name });
}
</script>

<template>
  <UModal
    description="Where this repository fetches from and pushes to."
    :title="`Remotes of ${name}`"
  >
    <template #body>
      <div class="flex flex-col text-13">
        <p v-if="remotes.length === 0" class="pb-3 text-dimmed">
          This repository has no remote yet.
        </p>
        <ul v-else class="flex flex-col">
          <li
            v-for="remote in remotes"
            :key="remote.name"
            class="flex items-center gap-3 border-b border-default py-2"
          >
            <span class="shrink-0 font-mono font-medium text-highlighted">{{ remote.name }}</span>
            <span class="min-w-0 flex-1 truncate font-mono text-toned">{{ remote.address }}</span>
            <UButton
              :aria-label="`Change the address of ${remote.name}`"
              icon="i-lucide-pencil"
              size="xs"
              title="Change the address"
              variant="ghost"
              @click="edit(remote)"
            />
            <UButton
              :aria-label="`Remove ${remote.name}`"
              color="error"
              icon="i-lucide-trash-2"
              size="xs"
              title="Remove the remote"
              variant="ghost"
              @click="remove(remote)"
            />
          </li>
        </ul>
        <form class="flex items-center gap-2 pt-3" @submit.prevent="save">
          <UInput
            v-model="form.name"
            aria-label="Name"
            class="w-24"
            :disabled="editedName !== ''"
            :placeholder="FIRST_NAME"
            :ui="{ base: 'font-mono' }"
          />
          <UInput
            v-model="form.address"
            aria-label="Address"
            class="min-w-0 flex-1"
            placeholder="https://github.com/you/my-mod.git"
            :ui="{ base: 'font-mono' }"
          />
          <UButton v-if="editedName !== ''" label="Cancel" variant="ghost" @click="stopEditing" />
          <UButton
            :disabled="form.name.trim() === '' || form.address.trim() === ''"
            :icon="saving.iconName"
            :label="saving.label"
            :loading="isRunning"
            type="submit"
          />
        </form>
      </div>
    </template>
  </UModal>
</template>
