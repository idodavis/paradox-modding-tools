<script setup lang="ts">
import type { NavigationMenuItem } from "@nuxt/ui";
import { useMutation, useQuery } from "@pinia/colada";
import { useEventBus, useEventListener } from "@vueuse/core";
import { useFuse } from "@vueuse/integrations/useFuse";
import { groupBy, sortBy } from "es-toolkit";
import { computed, nextTick, shallowRef, useTemplateRef, watch } from "vue";
import { useRouter } from "vue-router";

import type { Setting } from "@services/app/models";
import type { Check } from "@services/health/models";
import * as workspace from "@services/workspace/service";
import {
  COMMANDS,
  EDITOR_KEYS,
  hasChangedShortcut,
  HEADINGS,
  listShortcuts,
  openPage,
  type Command,
} from "@/app/commands";
import ColorPicker from "@/components/ColorPicker.vue";
import InstallsDialog from "@/components/InstallsDialog.vue";
import InstallVersion from "@/components/InstallVersion.vue";
import ScriptSnippet from "@/components/ScriptSnippet.vue";
import SettingRow from "@/components/SettingRow.vue";
import { useHeadingInView } from "@/components/useHeadingInView";
import ValueField from "@/components/ValueField.vue";
import { confirm } from "@/lib/feedback";
import { matchQuery, plural } from "@/lib/format";
import { checksQuery, topicsQuery } from "@/queries/health";
import { languagesQuery } from "@/queries/workspace";
import { useEditorStore } from "@/stores/editor";
import { gameIcon, SETTING_TEXTS, useSettingsStore } from "@/stores/settings";
import { COMMAND_BUS } from "@/stores/windows";
import { useWorkspaceStore } from "@/stores/workspace";

import AgentsSection, { findAgentsTab } from "./AgentsSection.vue";
import { SETTINGS_PAGES } from "./pages";
import SettingsHeading from "./SettingsHeading.vue";
import ShortcutRow from "./ShortcutRow.vue";

/** What the open workspace's page holds that is no setting, as its name. */
interface Field {
  field: "name" | "language" | "install" | "mods" | "colors" | "gameColor" | "remove";
  section: string;
  heading: string;
  label: string;
  description: string;
  words: string;
}

type CommandRow = Command & { section: string; words: string };
type CheckRow = Check & { section: string; heading: string; prefix: string; words: string };
type Row = Setting | CommandRow | CheckRow | Field;
type EditorKey = (typeof EDITOR_KEYS)[number];

/** Rows under one heading, which is "" for those with none. */
interface Group {
  label: string;
  description?: string;
  rows: readonly (Row | EditorKey)[];
  /** The commands that stand under the rows as buttons. */
  buttons?: readonly Command[];
}

const FIELDS: readonly Field[] = (
  [
    {
      field: "name",
      label: "Name",
      description:
        "Its folder in Documents is renamed too, unless it holds a mod or another workspace's agents.",
      words: "rename title",
    },
    {
      field: "language",
      label: "Localization Language",
      description: "Used for localization gaps, hover text and new mods' localization files.",
      words: "translation english",
    },
    {
      field: "install",
      label: "Game Install",
      description: "The game files this workspace reads. Changing it reads the workspace again.",
      words: "folder version path",
    },
    {
      field: "mods",
      label: "Load Order",
      description: "The mods in the order the game loads them, each with its own settings.",
      words: "mods add external workshop calendar eras",
    },
    {
      field: "colors",
      label: "Mod Colors",
      description: "Each mod gets a color when it joins a workspace and keeps it.",
      words: "origin automatic",
    },
    {
      field: "gameColor",
      label: "Game Color",
      description: "The color of the game's own files beside those of your mods.",
      words: "vanilla origin",
    },
    {
      field: "remove",
      label: "Remove This Workspace",
      description: "Its mods' folders stay on your disk.",
      words: "delete",
    },
  ] as const
).map((field) => ({ ...field, section: "workspace", heading: "Workspace" }));
const CHECKS_SETTING = "code.checks";
const SAMPLE = `my_events.0001 = {
\ttype = character_event
\ttitle = my_events.0001.t
\ttrigger = { is_adult = yes }
\t# A chaplain asks for gold
\toption = { add_gold = -50 }
}`;

const router = useRouter();
const settings = useSettingsStore();
const store = useWorkspaceStore();
const commandBus = useEventBus(COMMAND_BUS);
const open = shallowRef(false);
const isHelpOpen = shallowRef(false);
const section = shallowRef("general");
const agentsTab = shallowRef("agents");
// The setting or the check that Settings was opened at, until the next click.
const highlighted = shallowRef("");

commandBus.on((command, target) => {
  if (command === "compare.show") open.value = false;
  if (command !== "settings.open") return;
  openAt(target);
  open.value = true;
});
useEventListener(document, "pointerdown", () => (highlighted.value = ""), { capture: true });
// A file that is shown would stand behind the dialog. One an agent shows is not the user's act.
useEditorStore().$onAction(({ name, args }) => {
  if (["showHere", "open"].includes(name) && !args.some((arg) => arg === "agent"))
    open.value = false;
});

/** Shows a page or a check by its id, a setting by its key, or the agent folder. */
function openAt(target = ""): void {
  const setting = settings.find(target);
  const check = checks.value?.find((row) => row.code === target);
  const tab = findAgentsTab(target);
  if (tab) agentsTab.value = tab;
  highlighted.value = setting?.key ?? check?.code ?? "";
  if (target) show(tab ? "agents" : check ? "checks" : (setting?.section ?? target));
}

const page = useTemplateRef("page");
// The dialog draws its page some ticks after it opens.
watch(
  [page, highlighted],
  ([shown, key]) =>
    shown &&
    key &&
    void nextTick(() => findInPage(`setting-${key}`)?.scrollIntoView({ block: "center" })),
  { flush: "post" },
);

function show(name: string): void {
  section.value = name;
  search.value = "";
  filter.value = "";
  isHelpOpen.value = false;
  page.value?.scrollTo(0, 0);
}

/** Returns an element of the page. The start page behind the dialog has a setting's row too. */
function findInPage(id: string): HTMLElement | null | undefined {
  return page.value?.querySelector<HTMLElement>(`#${CSS.escape(id)}`);
}

const id = computed(() => store.activeId());
// One that does not open has its page too, where its install can be changed.
const active = computed(() => store.active());
const record = computed(() => active.value?.record);
const sections = computed(() =>
  SETTINGS_PAGES.filter((_, part) => part !== 1 || record.value).map((part) =>
    part.map((row) => ({ ...row, label: row.label ?? record.value?.name ?? "" })),
  ),
);
const current = computed(() => {
  const all = sections.value.flat();

  return all.find((row) => row.value === section.value) ?? all[0];
});

const { data: checks } = useQuery(checksQuery);
const { data: topics } = useQuery(topicsQuery);
const checkRows = computed<CheckRow[]>(() =>
  (topics.value ?? []).flatMap(({ key, label }) =>
    (checks.value ?? [])
      .filter((check) => check.topic === key)
      .map((check) => ({
        ...check,
        section: "checks",
        heading: label,
        prefix: "Check:",
        words: check.code,
      })),
  ),
);
const filter = shallowRef("");

const rows = computed<Row[]>(() => {
  const shortcuts = settings.rows.find((row) => row.type === "shortcuts");
  // Under each heading, the commands with keys come first.
  const commands = sortBy(COMMANDS, [
    (command) => HEADINGS.indexOf(command.heading),
    (command) => !listShortcuts(command)[0]?.length,
  ]);

  return [
    // Each check has a row of its own, so the setting is not found by their names.
    ...settings.rows
      .filter((row) => row !== shortcuts)
      .map((row) => (row.type === "checks" ? { ...row, choices: [] } : row)),
    ...checkRows.value,
    ...commands.map((command) => ({
      ...command,
      section: "keyboard",
      words: `${shortcuts?.label} ${shortcuts?.words} ${describeKeys(command)}`,
    })),
    ...(record.value ? FIELDS : []),
  ];
});
const changed = computed(() =>
  rows.value.filter(
    (row) =>
      (isSetting(row) && settings.isChanged(row)) || (isCommand(row) && hasChangedShortcut(row)),
  ),
);

const search = shallowRef("");
const query = computed(() => search.value.trim().replaceAll("+", " "));
const { results } = useFuse(query, rows, {
  fuseOptions: {
    keys: ["label", ...SETTING_TEXTS],
    // Looser, "ctrl shift p" finds the shortcuts one letter off it.
    threshold: 0.07,
    ignoreLocation: true,
  },
});
const found = computed(() => {
  const hits = new Set(results.value.map((hit) => hit.item));

  return rows.value.filter((row) => hits.has(row));
});

/** The rows shown, under their headings: a page's own, or those of every page under its title. */
const groups = computed<Group[]>(() => {
  const name = current.value.value;
  if (query.value) return groupByPage(found.value);
  if (name === "changed") return groupByPage(changed.value);
  if (name === "agents") return [];
  const own = rows.value.filter(
    (row) =>
      row.section === name && (!isCheck(row) || matchQuery(filter.value, row.label, row.code)),
  );
  const listed: Group[] = Object.entries(groupBy(own, (row) => row.heading)).map(
    ([label, rows]) => ({ label, description: countChecks(label), rows }),
  );
  if (name === "general") {
    const buttons = COMMANDS.filter((command) => command.id.startsWith("folder."));
    listed.push({ label: "PMT's Folders", rows: [], buttons });
  }

  if (name === "keyboard") {
    const description = "Built into the editor. These cannot be changed.";
    listed.push({ label: "Editor", description, rows: EDITOR_KEYS });
  }

  if (name === "workspace") {
    const different = rows.value.filter((row) => isSetting(row) && settings.isOwn(row.key));
    const description = different.length
      ? "All other settings use the values for all workspaces."
      : "To override a setting here, open the … menu at the end of its row.";
    listed.push({ label: "Overrides", description, rows: different });
  }

  return listed;
});

const rail = computed<NavigationMenuItem[][]>(() =>
  sections.value.map((part) =>
    part.map((row) => {
      const listed = query.value ? found.value.filter((hit) => hit.section === row.value) : [];
      const count = row.value === "changed" ? changed.value.length : listed.length;
      const game = row.value === "workspace" && gameIcon(active.value?.game?.id ?? "");

      return {
        label: row.label,
        ...(game ? { avatar: { src: game } } : { icon: row.icon }),
        active: !query.value && row.value === current.value.value,
        badge: count || undefined,
        disabled: !!query.value && !count,
        class: query.value && !count ? "opacity-45" : undefined,
        onSelect: () => show(row.value),
      };
    }),
  ),
);

const headings = computed(() =>
  query.value ? [] : groups.value.map((group) => group.label).filter(Boolean),
);
const { inView, goTo } = useHeadingInView(page, () =>
  headings.value.length ? [...(page.value?.querySelectorAll("h2") ?? [])] : [],
);
/** The headings of the page to go to, the one in view marked. */
const contents = computed<NavigationMenuItem[]>(() =>
  headings.value.map((label, index) => ({
    label,
    active: index === Math.max(0, inView.value),
    onSelect: () => goTo(index),
  })),
);

function isSetting(row: Row | EditorKey): row is Setting {
  return "appOnly" in row;
}

function isCheck(row: Row | EditorKey): row is CheckRow {
  return "topic" in row;
}

/** Returns how many checks under a heading are on, or undefined if it has none. */
function countChecks(heading: string): string | undefined {
  const all = checkRows.value.filter((row) => row.heading === heading);

  return all.length ? `${all.filter(isCheckOn).length} of ${all.length} on` : undefined;
}

/** The setting lists the checks that are off. */
function isCheckOn({ code }: Check): boolean {
  return !settings.list(CHECKS_SETTING).includes(code);
}

function isCommand(row: Row | EditorKey): row is CommandRow {
  return "when" in row;
}

/** Tells whether rows show their work on a sample of script. */
function isSampled({ rows }: Group): boolean {
  return rows.some((row) => isSetting(row) && row.type === "font");
}

function groupByPage(listed: Row[]) {
  return sections.value
    .flat()
    .map(({ value, label }) => ({ label, rows: listed.filter((row) => row.section === value) }))
    .filter((group) => group.rows.length);
}

/** Returns a command's shortcuts as they are typed, such as "ctrl shift p". */
function describeKeys(command: Command): string {
  const typed = listShortcuts(command).flat().join(" ");

  return typed.replaceAll("meta", "ctrl").replaceAll("arrow", "");
}

/** The settings that the page lists as rows, which the page of the agents does not. */
const pageSettings = computed(() =>
  query.value || !groups.value.length
    ? []
    : settings.rows.filter((row) => row.section === current.value.value),
);
const resettable = computed(() =>
  pageSettings.value.filter((row) => settings.appValue(row.key) !== row.default),
);

async function resetSection(): Promise<void> {
  const confirmed = await confirm.open({
    title: `Reset ${current.value.label}?`,
    body: "The settings on this page go back to their defaults. Values set for one workspace stay.",
    confirm: "Reset",
    destructive: true,
  });
  if (confirmed) settings.reset(resettable.value.map((row) => row.key));
}

const { update } = store;
const { data: languages } = useQuery(() => ({
  ...languagesQuery(record.value?.install ?? ""),
  enabled: !!record.value?.install,
}));
// A workspace with no language of its own uses the game's base language.
const baseLanguage = computed(() => languages.value?.find((language) => language.base)?.folder);
const isPickingInstall = shallowRef(false);

function pickInstall(install = ""): void {
  if (record.value) update({ ...record.value, install });
}

/** Renames the workspace. The box gets the old name again where it was emptied or Go refused. */
const { mutate: rename } = useMutation({
  mutation: async (event: Event) => {
    const input = event.target as HTMLInputElement;
    if (!record.value) return;
    const name = input.value.trim() || record.value.name;
    input.value = name;
    if (name !== record.value.name) await workspace.UpdateWorkspace({ ...record.value, name });
  },
  onError: (_error, event) => {
    (event.target as HTMLInputElement).value = record.value?.name ?? "";
  },
});

async function removeWorkspace(): Promise<void> {
  if (!record.value || !(await store.remove(record.value))) return;
  open.value = false;
  void router.push({ name: "library" });
}

// The record holds the game's automatic color as "".
const GAME_COLORS = [{ value: "", background: "var(--game)", label: "Automatic" }];

const isCustom = computed(
  () => !!record.value?.gameColor || store.listMods().some((mod) => store.isCustom(mod.color)),
);
const { mutate: resetColors } = useMutation({ mutation: () => workspace.ResetColors(id.value) });

function openLoadOrder(): void {
  open.value = false;
  openPage("load-order");
}
</script>

<template>
  <UModal
    v-model:open="open"
    title="Settings"
    description="Changes are saved automatically."
    :ui="{
      content: 'h-[min(55rem,92vh)] sm:max-w-[min(85rem,94vw)]',
      header: 'min-h-13 py-2.5 pe-14 sm:pe-14',
      wrapper: 'flex-1',
      body: '@container flex min-h-0 flex-1 overflow-hidden p-0 sm:p-0',
    }"
  >
    <template #actions>
      <UPopover v-model:open="isHelpOpen" :content="{ align: 'end' }">
        <UButton label="Help" icon="i-lucide-circle-help" variant="ghost" size="sm" />
        <template #content>
          <div class="flex w-100 flex-col p-2">
            <button
              v-for="row in sections.flat()"
              :key="row.value"
              type="button"
              class="flex flex-col items-start rounded-md px-2 py-1.5 text-start hover:bg-accented"
              @click="show(row.value)"
            >
              <span class="text-13 text-highlighted">{{ row.label }}</span>
              <span class="text-12 text-dimmed">{{ row.about }}</span>
            </button>
          </div>
        </template>
      </UPopover>
    </template>
    <template #body>
      <nav
        class="flex w-62 shrink-0 flex-col gap-3 overflow-y-auto border-e border-default bg-muted px-2.5 py-3.5"
      >
        <UInput v-model="search" icon="i-lucide-search" placeholder="Find a setting" size="sm" />
        <UNavigationMenu
          :items="rail"
          orientation="vertical"
          :ui="{ linkLabel: 'text-start whitespace-normal', link: 'text-13' }"
        />
      </nav>
      <div
        ref="page"
        class="relative flex min-w-0 grow scroll-pt-5 flex-col gap-5 overflow-y-auto px-8 py-6"
      >
        <div class="flex items-center gap-3">
          <div class="flex min-w-0 grow flex-col gap-0.5">
            <h1 class="text-20">
              {{ query ? plural(found.length, "setting") : current.label }}
            </h1>
            <p class="text-13 text-dimmed">
              {{ query ? `for “${search.trim()}”` : current.about }}
            </p>
          </div>
          <UButton
            v-if="pageSettings.length"
            label="Reset this page"
            icon="i-lucide-rotate-ccw"
            variant="ghost"
            :disabled="!resettable.length"
            @click="resetSection()"
          />
        </div>
        <UInput
          v-if="!query && current.value === 'checks'"
          v-model="filter"
          icon="i-lucide-search"
          :placeholder="`Filter ${plural(checkRows.length, 'check')}`"
        />
        <p v-if="filter && !headings.length" class="text-13 text-dimmed">No check matches.</p>

        <section
          v-for="group in groups"
          :key="group.label"
          :class="isSampled(group) && 'items-center gap-x-6 @7xl:grid @7xl:grid-cols-[3fr_2fr]'"
        >
          <SettingsHeading v-if="group.label" class="col-span-full mt-2">
            {{ group.label }}
            <span v-if="group.description" class="text-12 font-normal text-dimmed">{{
              group.description
            }}</span>
          </SettingsHeading>
          <div class="divide-y divide-default">
            <template v-for="row in group.rows" :key="row.label">
              <SettingRow
                v-if="isSetting(row)"
                :setting-key="row.key"
                :is-compared="!query && current.value === 'workspace'"
                :is-highlighted="row.key === highlighted"
                :is-away="group.label !== row.heading"
                @open="openAt(row.key)"
              />
              <ValueField
                v-else-if="isCheck(row)"
                v-bind="{ id: `setting-${row.code}` }"
                class="px-0"
                :class="row.code === highlighted && 'bg-(--accent-soft)'"
                kind="switch"
                :value="String(isCheckOn(row))"
                :label="row.label"
                :help="row.description"
                @update:value="settings.writeItem(CHECKS_SETTING, row.code, $event !== 'true')"
              />
              <ShortcutRow v-else-if="isCommand(row)" :command="row" />
              <div v-else-if="'kbds' in row" class="flex min-h-11 items-center gap-2.5 text-13">
                <span class="min-w-0 grow truncate">{{ row.label }}</span>
                <span class="flex min-w-32 justify-center gap-0.5">
                  <UKbd v-for="kbd in row.kbds" :key="kbd" :value="kbd" />
                </span>
                <span class="size-7 shrink-0" />
              </div>
              <UFormField
                v-else-if="record"
                class="px-0 py-2.75"
                :label="row.label"
                :description="row.description"
                orientation="horizontal"
                :ui="{ label: 'text-13 text-highlighted' }"
              >
                <UInput
                  v-if="row.field === 'name'"
                  :model-value="record.name"
                  class="w-80"
                  @change="rename"
                />
                <USelect
                  v-else-if="row.field === 'language'"
                  :model-value="record.language || baseLanguage"
                  :items="languages ?? []"
                  value-key="folder"
                  class="w-60"
                  @update:model-value="update({ ...record, language: $event })"
                />
                <div v-else-if="row.field === 'install' && active" class="flex items-center gap-3">
                  <div class="flex max-w-80 min-w-0 flex-col text-end">
                    <span class="text-13"
                      >{{ active.install.name }} <InstallVersion :install="active.install"
                    /></span>
                    <span
                      class="truncate font-mono text-12 text-dimmed"
                      :title="active.install.path"
                    >
                      {{ active.install.path }}
                    </span>
                    <span v-if="!active.install.found" class="text-12 text-error">
                      Folder not found
                    </span>
                  </div>
                  <UButton label="Change…" @click="isPickingInstall = true" />
                </div>
                <div v-else-if="row.field === 'mods'" class="flex items-center gap-3 text-13">
                  {{ plural(record.mods?.length ?? 0, "mod") }}
                  <UButton
                    label="Open Load Order"
                    icon="i-lucide-layers"
                    @click="openLoadOrder()"
                  />
                </div>
                <ColorPicker
                  v-else-if="row.field === 'gameColor'"
                  :model-value="record.gameColor"
                  :items="GAME_COLORS"
                  note="Automatic, a grey of the theme"
                  @update:model-value="update({ ...record, gameColor: $event })"
                />
                <UButton
                  v-else-if="row.field === 'colors'"
                  label="Reset all to automatic"
                  :disabled="!isCustom"
                  @click="resetColors()"
                />
                <UButton
                  v-else
                  label="Remove"
                  icon="i-lucide-trash-2"
                  color="error"
                  variant="ghost"
                  @click="removeWorkspace()"
                />
              </UFormField>
            </template>
          </div>
          <div v-if="group.buttons" class="flex gap-2 pt-1">
            <UButton
              v-for="command in group.buttons"
              :key="command.id"
              :label="command.label"
              :icon="command.icon"
              @click="command.onSelect?.($event)"
            />
          </div>
          <ScriptSnippet
            v-if="isSampled(group)"
            :text="SAMPLE"
            :line="8"
            class="my-2 rounded-md pb-2"
          />
        </section>

        <AgentsSection
          v-if="!query && current.value === 'agents'"
          v-model:tab="agentsTab"
          :highlight="highlighted"
        />
      </div>
      <div
        v-if="headings.length > 1"
        class="hidden w-46 shrink-0 overflow-y-auto py-6.5 pe-4 @6xl:block"
      >
        <span class="text-12 font-semibold">On This Page</span>
        <UNavigationMenu
          :items="contents"
          orientation="vertical"
          variant="link"
          class="mt-2"
          :ui="{
            list: 'border-s border-accented',
            link: '-ms-px border-s-2 border-transparent text-12 data-active:border-primary',
            linkLabel: 'text-start whitespace-normal',
          }"
        />
      </div>
      <InstallsDialog
        v-if="active"
        v-model:open="isPickingInstall"
        :install-id="active.record.install"
        :game-id="active.game?.id ?? ''"
        @update:install-id="pickInstall"
      />
    </template>
  </UModal>
</template>
