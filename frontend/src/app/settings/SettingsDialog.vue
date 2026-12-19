<script setup lang="ts">
import { useQuery } from "@pinia/colada";
import { computed, nextTick, ref } from "vue";

import { useSettings } from "@/app/useSettings";
import { useWorkspaces } from "@/app/useWorkspaces";
import { formatCount } from "@/lib/format";
import { matchesQuery, useResetSettings } from "@/queries/app";
import type { Range } from "@internal/jomini";
import type { Setting } from "@services/app";

import SettingsRow from "./SettingsRow.vue";
import SettingsWorkspace from "./SettingsWorkspace.vue";

const emit = defineEmits<{ close: [] }>();

/**
 * What Settings shows: a page by its section, or a setting by its key, on its page and lit until
 * the next click. "" is the first page.
 */
const shown = defineModel<string>("shown", { required: true });

const { workspaceId, settings } = useSettings();
const { workspacesState } = useWorkspaces();
const { mutate: resetSettings } = useResetSettings();

const workspace = computed(() =>
  workspacesState.value.data?.find((other) => other.id === workspaceId.value),
);

// The pages of Settings are the catalog's sections, the open workspace's own among them, and one
// more for what the user changed.
interface SettingsPage {
  /** The section of the catalog whose settings the page lists. */
  section: string;
  title: string;
  icon: string;
}

const WORKSPACE_SECTION = "workspace";
const CHANGED_SECTION = "changed";
const SETTINGS_PAGES: SettingsPage[] = [
  { section: "general", title: "General", icon: "i-lucide-sliders-horizontal" },
  { section: "appearance", title: "Appearance", icon: "i-lucide-palette" },
  { section: "code", title: "Code", icon: "i-lucide-code" },
  { section: "keyboard", title: "Keyboard", icon: "i-lucide-keyboard" },
  { section: "agents", title: "Agents", icon: "i-lucide-bot" },
  { section: WORKSPACE_SECTION, title: "", icon: "i-lucide-folder" },
  { section: CHANGED_SECTION, title: "Changed by you", icon: "i-lucide-pencil-line" },
];

/** Returns the settings a page lists: its section's, and on the workspace's page its own too. */
function listPageSettings(section: string) {
  return settings.value.filter((setting) => {
    if (section === CHANGED_SECTION) {
      return setting.isChanged || setting.isOwn;
    }
    return setting.section === section || (section === WORKSPACE_SECTION && setting.isOwn);
  });
}

const settingsPages = computed(() =>
  SETTINGS_PAGES.filter(
    (settingsPage) => settingsPage.section !== WORKSPACE_SECTION || workspace.value,
  ).map((settingsPage) => {
    const listed = listPageSettings(settingsPage.section);

    const headings = listed.map((setting) => nameHeading(setting, settingsPage.section));

    return {
      ...settingsPage,
      title: namePage(settingsPage),
      headings: [...new Set(headings)].filter(Boolean),
      labels: listed.map((setting) => setting.label).join(", "),
    };
  }),
);
const shownSetting = computed(() => settings.value.find((setting) => setting.key === shown.value));
const shownPage = computed(() => {
  const section = shownSetting.value?.section ?? shown.value;

  return (
    settingsPages.value.find((settingsPage) => settingsPage.section === section) ??
    settingsPages.value[0]
  );
});

/** Returns a page's title: its own, and the open workspace's name on the workspace's page. */
function namePage(settingsPage: SettingsPage) {
  return settingsPage.title || (workspace.value?.name ?? "");
}

/**
 * Returns the heading a setting stands under on a page: its own on its section's page, and its
 * page's title where the page lists settings of other sections.
 */
function nameHeading(setting: Setting, section: string) {
  if (setting.section === section) {
    return setting.heading;
  }
  if (section === WORKSPACE_SECTION) {
    return "Set for this workspace alone";
  }

  const ownPage = SETTINGS_PAGES.find((settingsPage) => settingsPage.section === setting.section);

  return ownPage ? namePage(ownPage) : "";
}

// Find lists the settings themselves, by Go's match on a setting's label, description and words.
const FIND_LIMIT = 30;
const sought = ref("");
const { data: hits } = useQuery(() => ({
  ...matchesQuery({
    typed: sought.value,
    choices: settings.value.map((setting) => [setting.label, setting.description, setting.words]),
    limit: FIND_LIMIT,
  }),
  enabled: sought.value !== "",
}));

// What is listed under each heading: the settings found, or those of the page shown. The
// workspace's page has the workspace's own record above them.
const isHelpShown = ref(false);
const shownWorkspace = computed(() =>
  shownPage.value.section === WORKSPACE_SECTION && sought.value === ""
    ? workspace.value
    : undefined,
);
const listedSettings = computed(() => {
  if (sought.value !== "") {
    const found = (hits.value ?? []).map((hit) => ({
      setting: settings.value[hit.choice],
      ranges: hit.ranges ?? [],
    }));

    return [{ heading: `${formatCount(found.length, "setting")} found`, found }];
  }

  const { section } = shownPage.value;
  const byHeading = Map.groupBy(listPageSettings(section), (setting) =>
    nameHeading(setting, section),
  );

  return [...byHeading].map(([heading, listed]) => ({
    heading,
    found: listed.map((setting) => ({ setting, ranges: [] as (Range[] | null)[] })),
  }));
});
const canReset = computed(
  () =>
    sought.value === "" && ![WORKSPACE_SECTION, CHANGED_SECTION].includes(shownPage.value.section),
);
const isNothingChanged = computed(
  () => shownPage.value.section === CHANGED_SECTION && listedSettings.value.length === 0,
);

function showPage(section: string) {
  shown.value = section;
  sought.value = "";
  isHelpShown.value = false;
}

async function showHeading(section: string, heading: string) {
  showPage(section);
  await nextTick();
  document.getElementById(`settings-${heading}`)?.scrollIntoView();
}

// The row Settings was opened at is lit until the next click.
function unlight() {
  if (shownSetting.value !== undefined) {
    shown.value = shownSetting.value.section;
  }
}

function resetSection() {
  resetSettings({
    keys: listPageSettings(shownPage.value.section).map((setting) => setting.key),
    workspaceId: "",
  });
}
</script>

<template>
  <UModal
    description="How PMT looks and behaves. Every change saves as you make it."
    title="Settings"
    :ui="{ content: 'sm:max-w-5xl' }"
  >
    <template #content>
      <div class="flex h-[80vh]" @click.capture="unlight">
        <nav
          class="flex w-56 shrink-0 flex-col gap-0.5 overflow-y-auto border-r border-default p-2"
        >
          <UInput
            v-model="sought"
            class="mb-2"
            icon="i-lucide-search"
            placeholder="Find a setting"
          />
          <template v-for="settingsPage in settingsPages" :key="settingsPage.section">
            <UButton
              :class="settingsPage === shownPage && !sought ? 'bg-accented text-highlighted' : ''"
              :icon="settingsPage.icon"
              :label="settingsPage.title"
              variant="ghost"
              @click="showPage(settingsPage.section)"
            />
            <UButton
              v-for="heading in settingsPage.headings"
              :key="heading"
              class="pl-8 text-dimmed"
              :label="heading"
              size="xs"
              variant="ghost"
              @click="showHeading(settingsPage.section, heading)"
            />
          </template>
        </nav>

        <section class="flex min-w-0 flex-1 flex-col">
          <header class="flex items-center gap-3 border-b border-default px-4 py-2">
            <h2 class="text-15 font-semibold text-highlighted">
              {{ sought ? "Find a setting" : shownPage.title }}
            </h2>
            <span class="flex-1 text-12 text-dimmed">Saved automatically</span>
            <UButton v-if="canReset" label="Reset this section" size="sm" @click="resetSection" />
            <UButton
              aria-label="Help"
              icon="i-lucide-circle-help"
              variant="ghost"
              @click="isHelpShown = !isHelpShown"
            />
            <UButton aria-label="Close" icon="i-lucide-x" variant="ghost" @click="emit('close')" />
          </header>

          <div v-if="isHelpShown" class="min-h-0 flex-1 overflow-y-auto px-4 py-3">
            <p class="mb-3 text-muted">
              Every change saves as you make it. Pick a page to open it. A setting is everyone's,
              and its row's menu sets it again for the open workspace alone.
            </p>
            <button
              v-for="settingsPage in settingsPages"
              :key="settingsPage.section"
              class="block w-full rounded-md px-2 py-2 text-left hover:bg-elevated"
              type="button"
              @click="showPage(settingsPage.section)"
            >
              <span class="block text-highlighted">{{ settingsPage.title }}</span>
              <span class="block text-12 text-muted">{{ settingsPage.labels }}</span>
            </button>
          </div>
          <div v-else class="min-h-0 flex-1 overflow-y-auto px-4 py-3">
            <SettingsWorkspace
              v-if="shownWorkspace"
              :key="shownWorkspace.id"
              :workspace="shownWorkspace"
              @removed="emit('close')"
            />
            <template v-for="listed in listedSettings" :key="listed.heading">
              <h3
                v-if="listed.heading"
                :id="`settings-${listed.heading}`"
                class="mt-4 mb-1 px-2 text-11 font-semibold text-dimmed uppercase first:mt-0"
              >
                {{ listed.heading }}
              </h3>
              <SettingsRow
                v-for="{ setting, ranges } in listed.found"
                :key="setting.key"
                :description-ranges="ranges[1] ?? []"
                :is-lit="setting === shownSetting"
                :label-ranges="ranges[0] ?? []"
                :setting="setting"
              />
            </template>
            <p v-if="isNothingChanged" class="p-2 text-dimmed">You have changed no setting.</p>
          </div>
        </section>
      </div>
    </template>
  </UModal>
</template>
