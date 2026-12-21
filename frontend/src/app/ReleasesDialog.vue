<script setup lang="ts">
import { useOverlay } from "@nuxt/ui/composables";
import { useQuery } from "@pinia/colada";
import { ref } from "vue";

import ArticleView from "@/components/ArticleView.vue";
import ConfirmDialog from "@/components/ConfirmDialog.vue";
import { formatDate } from "@/lib/format";
import { releasesQuery, updateQuery, useInstallRelease, versionQuery } from "@/queries/app";
import type { Release } from "@services/app";

const { state: releasesState } = useQuery(releasesQuery);
const { data: version } = useQuery(versionQuery);
const {
  data: update,
  error: updateError,
  isLoading: isFindingUpdate,
  refetch: findUpdate,
} = useQuery(updateQuery);
const { mutate: installRelease } = useInstallRelease();
const confirmDialog = useOverlay().create(ConfirmDialog);

// The list at the left has each release with the highest headings of its notes, and folds away.
const isListFolded = ref(false);

function listHeadings(release: Release) {
  const headings = release.notes.headings ?? [];
  const topLevel = Math.min(...headings.map((heading) => heading.headingLevel));

  return headings.filter((heading) => heading.headingLevel === topLevel);
}

function showPlace(id: string) {
  document.getElementById(id)?.scrollIntoView();
}

// Going back to an older release is asked first, since it may not read what this one wrote.
async function install(release: Release) {
  const isConfirmed =
    !release.isOlder ||
    (await confirmDialog.open({
      title: `Install ${release.version}?`,
      description: [
        `PMT restarts into ${release.version}. Your settings and workspaces stay.`,
        `If ${release.version} cannot read them, it starts empty and leaves them alone until you`,
        `update again. Update passes ${version.value} by until a newer version is out.`,
      ].join(" "),
      confirmLabel: "Install",
    }));

  if (isConfirmed) {
    installRelease(release.version);
  }
}
</script>

<template>
  <UModal
    title="Releases"
    :ui="{ content: 'sm:max-w-4xl', body: 'flex h-[70vh] p-0 sm:p-0', footer: 'justify-end' }"
  >
    <template #body>
      <p v-if="releasesState.status === 'pending'" class="p-4 text-dimmed">Reading the releases…</p>
      <UAlert
        v-else-if="releasesState.status === 'error'"
        class="m-4 h-fit"
        color="error"
        :description="releasesState.error.message"
        title="The releases could not be read"
      />
      <template v-else>
        <nav
          class="flex shrink-0 flex-col gap-0.5 overflow-y-auto border-r border-default p-2"
          :class="isListFolded ? '' : 'w-52'"
        >
          <div class="flex items-center justify-between gap-2 pl-2.5 text-12 text-toned">
            <span v-if="!isListFolded">On this page</span>
            <UButton
              :aria-label="isListFolded ? 'Show the list' : 'Hide the list'"
              :icon="isListFolded ? 'i-lucide-panel-left-open' : 'i-lucide-panel-left-close'"
              size="xs"
              square
              variant="ghost"
              @click="isListFolded = !isListFolded"
            />
          </div>
          <template v-if="!isListFolded">
            <template v-for="release in releasesState.data" :key="release.version">
              <UButton
                class="mt-1.5 justify-between font-semibold text-highlighted"
                :label="release.version"
                variant="ghost"
                @click="showPlace(`release-${release.version}`)"
              >
                <template v-if="release.isRunning" #trailing>
                  <UBadge color="primary" label="Running" size="sm" variant="subtle" />
                </template>
              </UButton>
              <button
                v-for="heading in listHeadings(release)"
                :key="heading.id"
                class="rounded-md py-1 pr-2 pl-6.5 text-start text-12 text-toned hover:bg-accented hover:text-highlighted"
                type="button"
                @click="showPlace(heading.id)"
              >
                {{ heading.title }}
              </button>
            </template>
          </template>
        </nav>
        <ArticleView class="min-w-0 flex-1" has-find-button>
          <section
            v-for="release in releasesState.data"
            :id="`release-${release.version}`"
            :key="release.version"
          >
            <h1>{{ release.version }}</h1>
            <p class="flex items-center gap-3">
              {{ formatDate(release.publishedAt) }}
              <UBadge
                v-if="release.isRunning"
                color="primary"
                label="Running"
                size="sm"
                variant="subtle"
              />
              <UButton
                v-else-if="release.canInstall"
                label="Install this version"
                size="sm"
                @click="install(release)"
              />
            </p>
            <!-- Go wrote the notes' HTML from the release's Markdown, and left out what could run. -->
            <!-- eslint-disable-next-line vue/no-v-html -->
            <div v-html="release.notes.html" />
          </section>
        </ArticleView>
      </template>
    </template>
    <template #footer>
      <p v-if="updateError" class="mr-auto text-error">
        The check for updates failed. {{ updateError.message }}
      </p>
      <UButton
        v-if="update"
        color="primary"
        icon="i-lucide-download"
        :label="`Update to ${update}`"
        variant="solid"
        @click="installRelease(update)"
      />
      <UButton
        v-else
        icon="i-lucide-refresh-cw"
        label="Check for updates"
        :loading="isFindingUpdate"
        @click="findUpdate()"
      />
    </template>
  </UModal>
</template>
