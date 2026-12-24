<script setup lang="ts">
import { useQuery } from "@pinia/colada";
import { computed, ref, useTemplateRef } from "vue";
import { useRouter } from "vue-router";

import { PAGES } from "@/app/pages";
import { useOpenedWorkspace } from "@/app/useOpenedWorkspace";
import { makeCodeFontFamily, useSettings } from "@/app/useSettings";
import { useWorkspaces } from "@/app/useWorkspaces";
import { askConfirm } from "@/lib/dialog";
import { formatCount } from "@/lib/format";
import { findGameIcon } from "@/lib/game";
import { matchesQuery, useResetSettings, useSaveSetting } from "@/queries/app";
import type { Range } from "@internal/jomini";
import { SettingKey, SettingOwner, SettingSection } from "@services/app";
import type { Setting } from "@services/app";

import SettingsSetting from "./SettingsSetting.vue";
import SettingsWorkspace from "./SettingsWorkspace.vue";

const emit = defineEmits<{ close: [] }>();

/**
 * What Settings is opened at until the next click: a setting by its key, on its page and lit, or
 * a page by its section. "" is the first page.
 */
const shown = defineModel<string>("shown", { required: true });

const router = useRouter();
const { settings, findSetting, readSetting } = useSettings();
const { workspaceId } = useOpenedWorkspace();
const { workspacesState, removeWorkspace } = useWorkspaces();
const { mutate: saveSetting } = useSaveSetting();
const { mutate: resetSettings } = useResetSettings();

const workspace = computed(() =>
  workspacesState.value.data?.find((other) => other.id === workspaceId.value),
);

// The pages of Settings are the catalog's sections, the open workspace's own among them, and one
// more for what the user changed.
const CHANGED_SECTION = "changed";

type PageSection = SettingSection | typeof CHANGED_SECTION;

interface SettingsPage {
  /** The section of the catalog whose settings the page lists. */
  section: PageSection;
  /** The page's title, and "" for the open workspace's page, which has the workspace's name. */
  title: string;
  icon: string;
  /** What the page holds, as Help says it. */
  description: string;
}

const SETTINGS_PAGES: SettingsPage[] = [
  {
    section: SettingSection.GeneralSection,
    title: "General",
    icon: "i-lucide-settings",
    description: "Tips for new modders, the pages a workspace shows and what it opens with.",
  },
  {
    section: SettingSection.AppearanceSection,
    title: "Appearance",
    icon: "i-lucide-palette",
    description: "The theme, light or dark, the size of the interface and the editor's text.",
  },
  {
    section: SettingSection.CodeSection,
    title: "Code",
    icon: "i-lucide-code",
    description: "Typing and reading script, the explorer and the terminal's shell.",
  },
  {
    section: SettingSection.KeyboardSection,
    title: "Keyboard",
    icon: "i-lucide-keyboard",
    description: "Every command's keys, and the ones you changed.",
  },
  {
    section: SettingSection.AgentsSection,
    title: "Agents",
    icon: "i-lucide-bot",
    description: "The port PMT's tools listen on, and what an agent may do without asking.",
  },
  {
    section: SettingSection.WorkspaceSection,
    title: "",
    icon: "",
    description: "Its name, language, game install and agent folder, and what it sets differently.",
  },
  {
    section: CHANGED_SECTION,
    title: "Changed by you",
    icon: "i-lucide-pencil-line",
    description: "Every setting you changed, each with its way back.",
  },
];

function namePage(section: PageSection) {
  const settingsPage = SETTINGS_PAGES.find((other) => other.section === section);

  return settingsPage?.title || (workspace.value?.name ?? "");
}

// The open workspace's page has rows of its own record beside its settings.
interface WorkspaceRow {
  name: "name" | "install" | "agentFolder";
  label: string;
  /** What a search also finds the row by, and shows it with. */
  description: string;
  words: string;
}

const WORKSPACE_HEADING = "This workspace";
const WORKSPACE_ROWS: WorkspaceRow[] = [
  { name: "name", label: "Name", description: "", words: "rename title" },
  {
    name: "install",
    label: "Game install",
    description: "The install of the game that this workspace's mods are read with.",
    words: "version folder path",
  },
  {
    name: "agentFolder",
    label: "Agent folder",
    description: "Where agents keep their plans and notes, and its color in the explorer.",
    words: "agents plans notes",
  },
];

/** A row Settings lists: a setting of the catalog, or a row of the open workspace's record. */
interface ListedRow {
  setting?: Setting;
  workspaceRow?: WorkspaceRow;
  /** The heading the row stands under, and the words beside that heading. */
  heading: string;
  headingNote?: string;
  /** Whether a setting's row sets the open workspace's own value, and not everyone's. */
  isDifferent?: boolean;
  /** Where a search fits the row's label and its description. */
  ranges?: (Range[] | null)[];
}

/** Returns whether the open workspace has its own value of a setting that every workspace has. */
function isSetDifferently(setting: Setting) {
  return setting.isOwn && setting.owner === SettingOwner.$zero;
}

/** Returns the rows a page lists, each with its heading there. */
function listPageRows(section: PageSection): ListedRow[] {
  if (section === CHANGED_SECTION) {
    return settings.value
      .filter((setting) => setting.isChanged || isSetDifferently(setting))
      .map((setting) => ({ setting, heading: namePage(setting.section) }));
  }

  const sectionSettings = settings.value.filter((setting) => setting.section === section);
  if (section !== SettingSection.WorkspaceSection) {
    return sectionSettings.map((setting) => ({ setting, heading: setting.heading }));
  }

  // The workspace's name comes first, then its settings, then the rest of its record and what it
  // sets differently.
  const recordRows = WORKSPACE_ROWS.map((workspaceRow) => ({ workspaceRow }));
  const ownRows = [
    ...recordRows.slice(0, 1),
    ...sectionSettings.map((setting) => ({ setting })),
    ...recordRows.slice(1),
  ];
  const differentRows = settings.value.filter(isSetDifferently).map((setting) => ({
    setting,
    isDifferent: true,
    heading: `Different in ${workspace.value?.name}`,
    headingNote: "every other setting is as it is everywhere",
  }));

  return [
    ...ownRows.map((ownRow) => ({ ...ownRow, heading: WORKSPACE_HEADING })),
    ...differentRows,
  ];
}

function findSection({ setting }: Pick<ListedRow, "setting">) {
  return setting?.section ?? SettingSection.WorkspaceSection;
}

// Find lists the rows themselves, from every page and each under its page's title, by Go's match
// on a row's label, its description and its words, a setting's choices among them.
const FIND_LIMIT = 30;
const WORKSPACE_NOTE = "only in this workspace";
const sought = ref("");
const findable = computed<ListedRow[]>(() =>
  [
    ...settings.value.map((setting) => ({ setting })),
    ...(workspace.value ? WORKSPACE_ROWS : []).map((workspaceRow) => ({ workspaceRow })),
  ].map((found: Pick<ListedRow, "setting" | "workspaceRow">) => {
    const section = findSection(found);
    const isWorkspaces = section === SettingSection.WorkspaceSection;

    return {
      ...found,
      heading: namePage(section),
      headingNote: isWorkspaces ? WORKSPACE_NOTE : found.setting?.heading,
    };
  }),
);

function listTexts({ setting, workspaceRow }: ListedRow) {
  const texts = setting ?? workspaceRow;
  const choiceLabels = (setting?.choices ?? []).map((choice) => choice.label);

  return [texts?.label ?? "", texts?.description ?? "", [texts?.words, ...choiceLabels].join(" ")];
}

const { data: hits } = useQuery(() => ({
  ...matchesQuery({
    typed: sought.value,
    choices: findable.value.map(listTexts),
    limit: FIND_LIMIT,
  }),
  enabled: sought.value !== "",
}));

// What is shown: the page of the setting asked for, else the page asked for, else the one picked,
// or the rows found.
const shownSetting = computed(() => findSetting(shown.value as SettingKey));
const pickedSection = ref<PageSection>(SettingSection.GeneralSection);
const shownSection = computed(() => {
  const askedPage = SETTINGS_PAGES.find(({ section }) => String(section) === shown.value);
  const section = shownSetting.value?.section ?? askedPage?.section ?? pickedSection.value;
  const isListed = section !== SettingSection.WorkspaceSection || workspace.value !== undefined;

  return isListed ? section : SettingSection.GeneralSection;
});
const isWorkspaceShown = computed(
  () => sought.value === "" && shownSection.value === SettingSection.WorkspaceSection,
);
const listedRows = computed<ListedRow[]>(() =>
  sought.value === ""
    ? listPageRows(shownSection.value)
    : (hits.value ?? [])
        // What is found stands in the order of the pages, as it is findable in.
        .toSorted((hit, other) => hit.choice - other.choice)
        .map((hit) => ({ ...findable.value[hit.choice], ranges: hit.ranges ?? [] })),
);
const listedGroups = computed(() => {
  const byHeading = Map.groupBy(
    listedRows.value,
    ({ heading, headingNote }) => `${heading} ${headingNote}`,
  );

  return [...byHeading.values()].map((grouped) => ({
    heading: grouped[0].heading,
    headingNote: grouped[0].headingNote,
    isSampled: grouped.some((listedRow) => listedRow.setting?.isSampled),
    listedRows: grouped,
  }));
});
const title = computed(() =>
  sought.value === ""
    ? namePage(shownSection.value)
    : formatCount(listedRows.value.length, "setting"),
);
const emptyText = computed(() =>
  sought.value === "" ? "You have changed no setting." : `No setting matches “${sought.value}”.`,
);
const canReset = computed(
  () =>
    sought.value === "" &&
    ![SettingSection.WorkspaceSection, CHANGED_SECTION].includes(shownSection.value),
);

// The list of pages has the shown page's headings under it. While Find is used, it has how many
// rows each page has among those found, and a page that has none is dimmed. What the user changed
// is counted and never dimmed.
const settingsPages = computed(() => {
  const changedCount = listPageRows(CHANGED_SECTION).length;

  return SETTINGS_PAGES.filter(
    ({ section }) => section !== SettingSection.WorkspaceSection || workspace.value,
  ).map((settingsPage) => {
    const { section } = settingsPage;
    const isShown = sought.value === "" && section === shownSection.value;
    const isWorkspaces = section === SettingSection.WorkspaceSection;
    const isChanged = section === CHANGED_SECTION;
    const headings = settings.value
      .filter((setting) => setting.section === section)
      .map((setting) => setting.heading);
    const foundCount = listedRows.value.filter(
      (listedRow) => findSection(listedRow) === section,
    ).length;

    let trailing = isWorkspaces && !isShown ? "this workspace" : "";
    if (isChanged) {
      trailing = String(changedCount);
    } else if (sought.value !== "") {
      trailing = String(foundCount || "");
    }

    return {
      ...settingsPage,
      title: namePage(section),
      picture: isWorkspaces ? findGameIcon(workspace.value?.game ?? "") : undefined,
      isShown,
      isDimmed: sought.value !== "" && !isChanged && trailing === "",
      trailing,
      headings: isShown ? [...new Set(headings)].filter(Boolean) : [],
    };
  });
});
const shownPage = computed(() => settingsPages.value.find((settingsPage) => settingsPage.isShown));

// The heading lit in the list is the one picked there, until the page is scrolled from where that
// took it; then it is the last one scrolled past, and the first until then.
const pageBox = useTemplateRef("pageBox");
const passedHeading = ref("");
const pickedTop = ref(-1);

function lightHeading() {
  const box = pageBox.value;
  if (!box || box.scrollTop === pickedTop.value) {
    return;
  }

  // A heading is passed a third of the way down, and all of them are at the page's end, which
  // the last ones never scroll further up than.
  const { top, height } = box.getBoundingClientRect();
  const isAtEnd = box.scrollTop + box.clientHeight >= box.scrollHeight - 1;
  const passed = [...box.querySelectorAll("h3")].filter(
    (heading) => isAtEnd || heading.getBoundingClientRect().top <= top + height / 3,
  );

  pickedTop.value = -1;
  passedHeading.value = passed.at(-1)?.id ?? "";
}

function nameHeadingId(heading: string) {
  return `settings-${heading}`;
}

function isHeadingLit(heading: string, position: number) {
  return passedHeading.value === ""
    ? position === 0
    : passedHeading.value === nameHeadingId(heading);
}

// Help lists the pages, and closes as one is picked from it.
const isHelpOpen = ref(false);

function showPage(section: PageSection) {
  pickedSection.value = section;
  shown.value = "";
  sought.value = "";
  isHelpOpen.value = false;
  passedHeading.value = "";
  pageBox.value?.scrollTo({ top: 0 });
}

function showHeading(heading: string) {
  const id = nameHeadingId(heading);

  document.getElementById(id)?.scrollIntoView();
  passedHeading.value = id;
  pickedTop.value = pageBox.value?.scrollTop ?? -1;
}

// The row Settings was opened at is lit until the next click, which leaves its page shown.
function unlight() {
  pickedSection.value = shownSection.value;
  shown.value = "";
}

const changedKeys = computed(() =>
  listPageRows(shownSection.value).flatMap(({ setting }) =>
    setting?.isChanged ? [setting.key] : [],
  ),
);

async function resetSection() {
  const keys = changedKeys.value;
  const counted = `${formatCount(keys.length, "setting")} ${keys.length === 1 ? "goes" : "go"}`;
  const isKeyboard = shownSection.value === SettingSection.KeyboardSection;
  const isConfirmed = await askConfirm({
    title: `Reset ${title.value}?`,
    description: `${isKeyboard ? "Your shortcuts go" : counted} back to PMT's own.`,
    confirmLabel: "Reset",
    isDestructive: true,
  });

  if (isConfirmed) {
    resetSettings({ keys, workspaceId: "" });
  }
}

// The workspace's page sets any setting that every workspace has for the open one alone, which
// then stands among what it sets differently, and removes the workspace.
const isPickerOpen = ref(false);
const ownableGroups = computed(() =>
  settingsPages.value
    .map((settingsPage) => ({
      id: settingsPage.section,
      label: settingsPage.title,
      items: settings.value
        .filter((setting) => setting.section === settingsPage.section && setting.canOwn)
        .map((setting) => ({
          label: setting.label,
          suffix: setting.heading,
          onSelect: () => {
            saveSetting({
              key: setting.key,
              value: setting.appValue,
              workspaceId: workspaceId.value,
            });
            isPickerOpen.value = false;
          },
        })),
    }))
    .filter((ownableGroup) => ownableGroup.items.length > 0),
);

async function remove() {
  if (workspace.value && (await removeWorkspace(workspace.value))) {
    emit("close");
    await router.push({ name: PAGES[0].name });
  }
}

// A few lines of script show the editor's text as it is set, each word with the variable of
// themes.css that colors it.
const SAMPLE_START = 8;
const SAMPLE_LINES = [
  [
    ["qe_vanilla_events.0001", "syn-definition"],
    [" = ", "syn-operator"],
    ["{", "fg-1"],
  ],
  [
    ["    type", "syn-field"],
    [" = ", "syn-operator"],
    ["character_event", "syn-keyword"],
  ],
  [
    ["    title", "syn-field"],
    [" = ", "syn-operator"],
    ["spymaster_task.0347.t", "syn-definition"],
  ],
  [
    ["    theme", "syn-field"],
    [" = ", "syn-operator"],
    ["intrigue", "syn-keyword"],
  ],
  [["}", "fg-1"]],
];
const sampleStyle = computed(() => ({
  fontFamily: makeCodeFontFamily(readSetting<string>(SettingKey.FontSetting)),
  fontSize: `${readSetting<number>(SettingKey.TextSizeSetting)}px`,
  lineHeight: readSetting<number>(SettingKey.LineHeightSetting),
}));

// Settings is as high as the app window, less the top bar, the status bar and 34px for each.
const DIALOG_UI = {
  content: "h-[calc(100dvh-137px)] max-h-none sm:max-h-none sm:max-w-275",
  body: "flex min-h-0 flex-1 overflow-hidden p-0 sm:p-0",
};
</script>

<template>
  <UModal description="Saved as you change them" title="Settings" :ui="DIALOG_UI">
    <template #actions>
      <UPopover v-model:open="isHelpOpen" :content="{ align: 'end' }">
        <UButton icon="i-lucide-circle-help" label="Help" variant="ghost" />
        <template #content>
          <div class="w-160 p-4">
            <p class="mb-2 px-2 text-12 text-muted">
              A setting is everyone's, and its row's menu sets it again for the open workspace
              alone. Pick a page to open it.
            </p>
            <div class="grid grid-cols-2 gap-x-3">
              <button
                v-for="settingsPage in settingsPages"
                :key="settingsPage.section"
                class="flex items-start gap-2.5 rounded-md px-2 py-1.5 text-left hover:bg-accented"
                type="button"
                @click="showPage(settingsPage.section)"
              >
                <img
                  v-if="settingsPage.picture"
                  alt=""
                  class="mt-0.5 size-4 rounded-sm"
                  :src="settingsPage.picture"
                />
                <UIcon
                  v-else
                  class="mt-0.5 size-4 shrink-0 text-dimmed"
                  :name="settingsPage.icon"
                />
                <span>
                  <span class="block text-13 font-medium text-highlighted">
                    {{ settingsPage.title }}
                  </span>
                  <span class="block text-12 text-dimmed">{{ settingsPage.description }}</span>
                </span>
              </button>
            </div>
          </div>
        </template>
      </UPopover>
    </template>

    <template #body>
      <div class="flex min-h-0 flex-1" @click.capture="unlight">
        <nav
          class="flex w-57 shrink-0 flex-col overflow-y-auto border-r border-default bg-muted px-3 pt-3.5 pb-3"
        >
          <UInput
            v-model="sought"
            class="mb-3 shrink-0"
            icon="i-lucide-search"
            placeholder="Find a setting"
          >
            <template v-if="sought" #trailing>
              <UButton
                aria-label="Clear"
                icon="i-lucide-x"
                size="xs"
                variant="link"
                @click="sought = ''"
              />
            </template>
          </UInput>
          <template v-for="settingsPage in settingsPages" :key="settingsPage.section">
            <hr
              v-if="settingsPage.section === SettingSection.WorkspaceSection"
              class="my-2.5 w-full shrink-0 border-default"
            />
            <button
              class="flex h-8.5 shrink-0 items-center gap-2.5 rounded-md px-2.5 text-left text-13 text-muted"
              :class="{
                'bg-primary/15 font-semibold text-highlighted': settingsPage.isShown,
                'hover:bg-accented': !settingsPage.isShown,
                'opacity-45': settingsPage.isDimmed,
                'mt-auto': settingsPage.section === CHANGED_SECTION,
              }"
              type="button"
              @click="showPage(settingsPage.section)"
            >
              <img
                v-if="settingsPage.picture"
                alt=""
                class="size-4.5 rounded-sm"
                :src="settingsPage.picture"
              />
              <UIcon
                v-else
                class="size-4 shrink-0"
                :class="settingsPage.isShown ? 'text-primary' : 'text-dimmed'"
                :name="settingsPage.icon"
              />
              <span class="min-w-0 truncate">{{ settingsPage.title }}</span>
              <span class="ms-auto shrink-0 text-12 font-normal text-dimmed">
                {{ settingsPage.trailing }}
              </span>
            </button>
            <button
              v-for="(heading, position) in settingsPage.headings"
              :key="heading"
              class="h-7 shrink-0 truncate pr-2.5 pl-9.5 text-left text-12 hover:text-highlighted"
              :class="isHeadingLit(heading, position) ? 'text-highlighted' : 'text-dimmed'"
              type="button"
              @click="showHeading(heading)"
            >
              {{ heading }}
            </button>
          </template>
        </nav>

        <section
          ref="pageBox"
          class="flex min-w-0 flex-1 flex-col overflow-y-auto bg-default px-8.5 pt-5"
          @scroll="lightHeading"
        >
          <div class="mb-0.5 flex shrink-0 items-center gap-3">
            <img
              v-if="shownPage?.picture"
              alt=""
              class="size-7.5 rounded-md"
              :src="shownPage.picture"
            />
            <h2 class="text-20 font-semibold text-highlighted">{{ title }}</h2>
            <span v-if="sought" class="text-12 text-dimmed">for “{{ sought }}”</span>
            <UButton
              v-if="canReset"
              class="ml-auto"
              :disabled="changedKeys.length === 0"
              icon="i-lucide-rotate-ccw"
              label="Reset this section"
              size="sm"
              variant="ghost"
              @click="resetSection"
            />
          </div>

          <div class="shrink-0 pb-3">
            <template
              v-for="listedGroup in listedGroups"
              :key="`${listedGroup.heading} ${listedGroup.headingNote}`"
            >
              <h3
                v-if="listedGroup.heading"
                :id="nameHeadingId(listedGroup.heading)"
                class="mt-8 mb-1 flex scroll-mt-5 items-baseline gap-2.25 text-15 font-semibold text-primary first:mt-4.5"
              >
                {{ listedGroup.heading }}
                <span v-if="listedGroup.headingNote" class="text-12 font-normal text-dimmed">
                  {{ listedGroup.headingNote }}
                </span>
              </h3>
              <div
                :class="listedGroup.isSampled ? 'grid grid-cols-[minmax(0,1fr)_21rem] gap-6.5' : ''"
              >
                <div>
                  <template
                    v-for="listedRow in listedGroup.listedRows"
                    :key="listedRow.setting?.key ?? listedRow.workspaceRow?.name"
                  >
                    <SettingsSetting
                      v-if="listedRow.setting"
                      :description-ranges="listedRow.ranges?.[1] ?? []"
                      :is-compact="sought !== ''"
                      :is-different="listedRow.isDifferent"
                      :is-lit="listedRow.setting === shownSetting"
                      :label-ranges="listedRow.ranges?.[0] ?? []"
                      :setting="listedRow.setting"
                      @show-workspace="showPage(SettingSection.WorkspaceSection)"
                    />
                    <SettingsWorkspace
                      v-else-if="listedRow.workspaceRow && workspace"
                      :description="sought && listedRow.workspaceRow.description"
                      :description-ranges="listedRow.ranges?.[1] ?? []"
                      :label="listedRow.workspaceRow.label"
                      :label-ranges="listedRow.ranges?.[0] ?? []"
                      :workspace="workspace"
                      :workspace-row="listedRow.workspaceRow.name"
                    />
                  </template>
                </div>
                <pre
                  v-if="listedGroup.isSampled"
                  class="self-center overflow-hidden rounded-md bg-(--bg-0) py-2.25"
                  :style="sampleStyle"
                ><span
                  v-for="(sampleLine, position) in SAMPLE_LINES"
                  :key="position"
                  class="block"
                ><span class="inline-block w-8.5 pr-3 text-right text-dimmed">{{ SAMPLE_START + position }}</span><span
                  v-for="[word, color] in sampleLine"
                  :key="word"
                  :style="{ color: `var(--${color})` }"
                >{{ word }}</span></span></pre>
              </div>
            </template>
            <p v-if="listedRows.length === 0" class="py-3 text-dimmed">
              {{ emptyText }}
            </p>
          </div>

          <template v-if="isWorkspaceShown && workspace">
            <div class="shrink-0 pb-3.25">
              <UPopover v-model:open="isPickerOpen" :content="{ align: 'start' }">
                <UButton
                  icon="i-lucide-plus"
                  :label="`Set something only for ${workspace.name}`"
                  size="sm"
                />
                <template #content>
                  <UCommandPalette
                    class="h-80 w-96"
                    :close="false"
                    :groups="ownableGroups"
                    placeholder="Find a setting"
                    :ui="{ input: '[&>input]:h-9 [&>input]:text-13' }"
                  />
                </template>
              </UPopover>
            </div>
            <footer
              class="mt-auto flex h-14 shrink-0 items-center gap-3 border-t border-default text-12 text-dimmed"
            >
              <span class="flex-1"
                >Removing a workspace leaves its mods' folders on your disk.</span
              >
              <UButton
                color="error"
                icon="i-lucide-trash-2"
                label="Remove this workspace"
                variant="soft"
                @click="remove"
              />
            </footer>
          </template>
        </section>
      </div>
    </template>
  </UModal>
</template>
