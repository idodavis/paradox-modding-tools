import { onActivated, onDeactivated, shallowRef, type Component, type ShallowRef } from "vue";
import type { RouteRecordInfo } from "vue-router";

import type { Workspace } from "@services/app/models";
import { ALMANAC_HELP, ALMANAC_START } from "@/pages/almanac/help";
import { CODE_HELP, CODE_START } from "@/pages/code/help";
import { HEALTH_HELP, HEALTH_START } from "@/pages/health/help";
import { HOME_HELP, HOME_START } from "@/pages/home/help";
import { LIBRARY_HELP, LIBRARY_START } from "@/pages/library/help";
import { LOAD_ORDER_HELP, LOAD_ORDER_START } from "@/pages/loadorder/help";
import { NEW_WORKSPACE_HELP } from "@/pages/newworkspace/help";
import { PATCH_CENTER_HELP, PATCH_CENTER_START } from "@/pages/patch/help";
import { PUBLISH_HELP, PUBLISH_START } from "@/pages/publish/help";
import { useSettingsStore } from "@/stores/settings";

/** One topic of a page's help: a heading and the text under it. */
interface HelpSection {
  heading: string;
  text: string;
}

/** The words PMT uses that a new modder may not know, each with its meaning. */
export const TERMS: readonly { term: string; meaning: string }[] = [
  {
    term: "workspace",
    meaning: "One game install and the mods you load with it. PMT reads them together.",
  },
  { term: "install", meaning: "The game's folder on this computer. PMT only reads it." },
  {
    term: "load order",
    meaning:
      "The order the game reads your mods in, after its own files. When two mods have the same file, the later one's copy is used.",
  },
  {
    term: "collection",
    meaning:
      "A Workshop item that lists other Workshop items. PMT publishes a workspace's mods as one, in load order.",
  },
  {
    term: "game files",
    meaning:
      "The game's own files. They are read-only; a mod changes them by overriding. Modders call them vanilla.",
  },
  {
    term: "external mod",
    meaning:
      "A mod PMT reads and never changes: read-only in Code and for agents, never published, and left out of Health's totals and of the mods Patch Center calls affected. A Workshop copy is always external, since Steam writes over changes to it. A local folder is yours until you switch External Mod on.",
  },
  {
    term: "game documentation",
    meaning:
      "The lists the game writes of its own effects, triggers, scopes, modifiers and data types when you type script_docs, then dump_data_types, in its console. Wikis call them the script docs and the data type dumps. PMT checks your script against them.",
  },
  {
    term: "game readme/info",
    meaning:
      "A note the game keeps in a folder, such as _traits.info or readme.txt, on what the folder holds and how its files are written. A folder's menu in the explorer opens it, and so does the Wiki pane for the file you are in.",
  },
  {
    term: "scope",
    meaning:
      "What a line of script acts on, such as a character or a country. Each effect and trigger works only in some scopes, and an event target such as root moves to another.",
  },
];

/** One page of the app, shown by the route of its name. */
export interface Page {
  title: string;
  component: () => Promise<Component>;
  help: readonly HelpSection[];
  /** The steps to start with, which Help numbers. */
  start?: readonly string[];
  icon?: string;
  /** Whether the page's path holds a workspace's id. */
  workspace?: true;
}

/** The app's pages by route name, the top bar's tabs in its order. */
export const PAGES = {
  library: {
    title: "Library",
    component: () => import("@/pages/library/LibraryPage.vue"),
    icon: "i-lucide-layout-grid",
    start: LIBRARY_START,
    help: LIBRARY_HELP,
  },
  "new-workspace": {
    title: "New Workspace",
    component: () => import("@/pages/newworkspace/NewWorkspacePage.vue"),
    help: NEW_WORKSPACE_HELP,
  },
  home: {
    title: "Home",
    component: () => import("@/pages/home/HomePage.vue"),
    icon: "i-lucide-house",
    workspace: true,
    start: HOME_START,
    help: HOME_HELP,
  },
  code: {
    title: "Code",
    component: () => import("@/pages/code/CodePage.vue"),
    icon: "i-lucide-code",
    workspace: true,
    start: CODE_START,
    help: CODE_HELP,
  },
  almanac: {
    title: "Almanac",
    component: () => import("@/pages/almanac/AlmanacPage.vue"),
    icon: "i-lucide-git-branch",
    workspace: true,
    start: ALMANAC_START,
    help: ALMANAC_HELP,
  },
  health: {
    title: "Health",
    component: () => import("@/pages/health/HealthPage.vue"),
    icon: "i-lucide-activity",
    workspace: true,
    start: HEALTH_START,
    help: HEALTH_HELP,
  },
  "patch-center": {
    title: "Patch Center",
    component: () => import("@/pages/patch/PatchCenterPage.vue"),
    icon: "i-lucide-newspaper",
    workspace: true,
    start: PATCH_CENTER_START,
    help: PATCH_CENTER_HELP,
  },
  "load-order": {
    title: "Load Order",
    component: () => import("@/pages/loadorder/LoadOrderPage.vue"),
    icon: "i-lucide-layers",
    workspace: true,
    start: LOAD_ORDER_START,
    help: LOAD_ORDER_HELP,
  },
  publish: {
    title: "Publish",
    component: () => import("@/pages/publish/PublishPage.vue"),
    icon: "i-lucide-upload",
    workspace: true,
    start: PUBLISH_START,
    help: PUBLISH_HELP,
  },
} as const satisfies Record<string, Page>;

/** The agent pane's help, shown after every workspace page's own. */
export const PANE_HELP: readonly HelpSection[] = [
  {
    heading: "The Agent Pane",
    text: "The agent pane chats with coding agents: Claude, GitHub Copilot and Codex, and agents of your own that Settings adds. Each runs on your computer and signs in to its own account; PMT never sees it. The button beside search (Ctrl Alt I) shows it beside any workspace page; ⤢ shows the session over the whole window, and the window button moves it into a window of its own.",
  },
  {
    heading: "Setting Up an Agent",
    text: "Settings, Agents, sets an agent up. PMT installs it from the Agent Client Protocol's registry into its own folder, with Node when your system has none new enough. An agent signs in its own way: in PMT's Terminal, or in your browser.",
  },
  {
    heading: "Tools and Permissions",
    text: "Every session is given PMT's tools, so the agent finds names, problems, Health's rows and what Almanac draws as PMT does, with your unsaved text. What the agent asks permission for shows in the session, and a link it asks to open shows as a card; nothing opens before you choose.",
  },
  {
    heading: "Attachments and Sessions",
    text: "What the page has in front of you goes with your prompt as an attachment, and ✕ leaves it out. Follow the agent opens the files it reads in the preview tab and keeps those it edits open. The session menu lists every session, with Rename, Archive and Delete. An edit can be undone from its row, or all of a session's at once from the files button.",
  },
];

export type PageName = keyof typeof PAGES;
/** Names a page whose path holds a workspace's id. */
export type WorkspacePage = {
  [N in PageName]: (typeof PAGES)[N] extends { workspace: true } ? N : never;
}[PageName];
declare module "vue-router" {
  interface TypesConfig {
    RouteNamedMap: {
      [N in PageName]: N extends WorkspacePage
        ? RouteRecordInfo<N, string, { id: string }, { id: string }>
        : RouteRecordInfo<N, string, Record<never, never>, Record<never, never>>;
    };
  }
}

export function isPage(name: string): name is PageName {
  return name in PAGES;
}

export function isWorkspacePage(name: PageName): name is WorkspacePage {
  return "workspace" in PAGES[name];
}

/** The workspace pages, each of which has a tab in the top bar. */
export const WORKSPACE_TOOLS = (Object.keys(PAGES) as PageName[]).filter(isWorkspacePage);

/** The top bar's tabs as the choices of a select. */
export const TOOL_CHOICES: { label: string; value: string }[] = WORKSPACE_TOOLS.map((tool) => ({
  label: PAGES[tool].title,
  value: tool,
}));

/** Returns the top bar's tabs that a value of their setting, which lists the hidden ones, leaves. */
export function listShownTools(
  hidden = useSettingsStore().value("appearance.hiddenPages"),
): WorkspacePage[] {
  return WORKSPACE_TOOLS.filter((tool) => !hidden.split(",").includes(tool));
}

/** Returns whether the kept-alive page that calls it is the one shown. */
export function useShown(): Readonly<ShallowRef<boolean>> {
  const shown = shallowRef(true);
  onActivated(() => (shown.value = true));
  onDeactivated(() => (shown.value = false));

  return shown;
}

/** Returns the route a workspace opens on: the page of its settings if shown, else the first that is. */
export function homeRoute(record: Workspace) {
  const settings = useSettingsStore();
  const shown = listShownTools(settings.valueIn(record, "appearance.hiddenPages"));
  const opensOn = settings.valueIn(record, "general.opensOn");
  const name = shown.find((tool) => tool === opensOn) ?? shown[0] ?? "code";

  return { name, params: { id: record.id } };
}
