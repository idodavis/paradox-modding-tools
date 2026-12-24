<script setup lang="ts">
import type { NavigationMenuItem } from "@nuxt/ui";
import { useQuery } from "@pinia/colada";
import { computed, ref } from "vue";

import ArticleView from "@/components/ArticleView.vue";
import { askConfirm } from "@/lib/dialog";
import { formatDate, formatError } from "@/lib/format";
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

// The list at the left has each release with the highest headings of its notes, and folds away.
const isListFolded = ref(false);
const listed = computed<NavigationMenuItem[]>(() =>
  (releasesState.value.data ?? []).map((release) => {
    const headings = release.notes.headings ?? [];
    const topLevel = Math.min(...headings.map((heading) => heading.headingLevel));

    return {
      label: release.version,
      open: true,
      onSelect: () => showPlace(`release-${release.version}`),
      children: headings
        .filter((heading) => heading.headingLevel === topLevel)
        .map((heading) => ({ label: heading.title, onSelect: () => showPlace(heading.id) })),
    };
  }),
);

function showPlace(id: string) {
  document.getElementById(id)?.scrollIntoView();
}

// Going back to an older release is asked first, since it may not read what this one wrote.
async function install(release: Release) {
  const isConfirmed =
    !release.isOlder ||
    (await askConfirm({
      title: `Install ${release.version}?`,
      description: `PMT restarts into ${release.version}, and your settings and workspaces stay. If ${release.version} cannot read them, it starts empty and leaves them alone until you update again, and Update offers nothing until a version newer than ${version.value} is out.`,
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
    :ui="{ content: 'sm:max-w-4xl', body: 'flex h-148 p-0 sm:p-0', footer: 'justify-end' }"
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
          <UNavigationMenu
            v-if="!isListFolded"
            :items="listed"
            orientation="vertical"
            :ui="{ link: 'py-1', linkTrailingIcon: 'hidden' }"
          />
        </nav>
        <ArticleView class="min-w-0 flex-1" has-find-button>
          <section
            v-for="release in releasesState.data"
            :id="`release-${release.version}`"
            :key="release.version"
            class="first:[&>h1]:mt-0"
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
        Looking for updates failed. {{ formatError(updateError) }}
      </p>
      <UButton
        v-if="update"
        color="primary"
        icon="i-lucide-download"
        :label="`Update to ${update}`"
        variant="solid"
        @click="installRelease(update)"
      />
      <UButton v-else label="Look for updates" :loading="isFindingUpdate" @click="findUpdate()" />
    </template>
  </UModal>
</template>
