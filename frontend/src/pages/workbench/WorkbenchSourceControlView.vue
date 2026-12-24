<script setup lang="ts">
import { useOverlay } from "@nuxt/ui/composables";
import { useQuery, useQueryCache } from "@pinia/colada";
import { Browser } from "@wailsio/runtime";
import { computed } from "vue";

import { useOpenedWorkspace } from "@/app/useOpenedWorkspace";
import OriginDot from "@/components/OriginDot.vue";
import { formatError } from "@/lib/format";
import { GIT_QUERY_KEYS, gitStatusQuery } from "@/queries/git";
import { Act } from "@services/git";

import { useGitActs } from "./useGitActs";
import WorkbenchSourceControlViewGraph from "./WorkbenchSourceControlViewGraph.vue";
import WorkbenchSourceControlViewRemotes from "./WorkbenchSourceControlViewRemotes.vue";
import WorkbenchSourceControlViewRepository from "./WorkbenchSourceControlViewRepository.vue";

const GIT_DOWNLOADS = "https://git-scm.com/downloads";

const { workspaceId, describePath } = useOpenedWorkspace();
const queryCache = useQueryCache();
const { runAct } = useGitActs();
const remotesDialog = useOverlay().create(WorkbenchSourceControlViewRemotes);
const { state: statusState } = useQuery(() => ({
  ...gitStatusQuery,
  enabled: workspaceId.value !== "",
}));

// A repository goes by the name of the first mod it holds, with how many more it holds, and a
// folder in none by its own mod's.
function describeFolders(folders: string[]) {
  const [first = "", ...others] = folders;
  const origin = describePath(first);
  const more = others.length > 0 ? ` + ${others.length}` : "";

  return { name: `${origin?.name || first}${more}`, color: origin?.color ?? "" };
}

const repositories = computed(() =>
  (statusState.value.data?.repositories ?? []).map((repository) => ({
    repository,
    ...describeFolders(repository.ownFolders ?? []),
  })),
);
const otherFolders = computed(() =>
  (statusState.value.data?.otherFolders ?? []).map((folder) => ({
    folder,
    ...describeFolders([folder]),
  })),
);
const choices = computed(() =>
  repositories.value.map(({ repository, name, color }) => ({
    value: repository.folder,
    label: name,
    color,
  })),
);

// The user's own ask reads everything of git again, as an act's end does.
function refresh() {
  void queryCache.invalidateQueries({ key: GIT_QUERY_KEYS.root });
}
</script>

<template>
  <div class="flex min-h-0 w-full flex-col">
    <p v-if="statusState.status === 'pending'" class="px-3 text-12 text-dimmed">Asking git…</p>
    <p v-else-if="statusState.status === 'error'" class="px-3 text-12 text-error">
      {{ formatError(statusState.error) }}
    </p>
    <UEmpty
      v-else-if="!statusState.data.isInstalled"
      icon="i-lucide-git-compare"
      size="sm"
      title="Git isn't installed on this computer"
      variant="naked"
    >
      <template #description>
        Source control keeps every version of your mods' files with git, so that a change can be
        read, taken back and shared. PMT looks for git again when it starts. Nothing else in PMT
        needs it.
      </template>
      <template #actions>
        <UButton
          icon="i-lucide-external-link"
          label="Get git"
          @click="Browser.OpenURL(GIT_DOWNLOADS)"
        />
      </template>
    </UEmpty>
    <template v-else>
      <!-- The lists take the height they need, and the Graph the rest, a third at the least. -->
      <div class="min-h-0 shrink overflow-y-auto">
        <WorkbenchSourceControlViewRepository
          v-for="listed in repositories"
          :key="listed.repository.folder"
          :color="listed.color"
          :name="listed.name"
          :repository="listed.repository"
          @refresh="refresh"
          @show-remotes="
            remotesDialog.open({ folder: listed.repository.folder, name: listed.name })
          "
        />
        <p v-if="repositories.length === 0" class="px-3 pb-2 text-12 text-dimmed">
          None of this workspace's folders is in a git repository.
        </p>
        <section v-if="otherFolders.length > 0" class="text-12">
          <h3 class="flex h-8 items-center px-3 font-medium text-muted">Not in a git repository</h3>
          <ul>
            <li
              v-for="listed in otherFolders"
              :key="listed.folder"
              class="flex h-tree-row items-center gap-2 ps-3 pe-1.5"
            >
              <OriginDot :color="listed.color" />
              <span class="min-w-0 flex-1 truncate">{{ listed.name }}</span>
              <UButton
                icon="i-lucide-git-branch-plus"
                label="Initialize"
                size="xs"
                @click="runAct(Act.ActInit, listed.folder)"
              />
            </li>
          </ul>
        </section>
      </div>
      <WorkbenchSourceControlViewGraph
        v-if="choices.length > 0"
        class="min-h-1/3 flex-1"
        :choices="choices"
      />
    </template>
  </div>
</template>
