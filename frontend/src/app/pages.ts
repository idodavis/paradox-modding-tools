import type { Component } from "vue";

import { findSettingValue } from "@/app/useSettings";
import { LIBRARY_HELP, LIBRARY_STEPS } from "@/pages/library/help";
import { NEW_WORKSPACE_HELP, NEW_WORKSPACE_STEPS } from "@/pages/newworkspace/help";
import { WORKBENCH_HELP, WORKBENCH_STEPS } from "@/pages/workbench/help";
import { SettingKey } from "@services/app";
import type { Setting } from "@services/app";

/** One heading of a page's help, with the text under it. */
export interface HelpSection {
  heading: string;
  text: string;
}

/** One page of the app: what a route shows, and what a tab of the top bar links to. */
export interface Page {
  /** Names the page's route, and is its path after the slash. */
  name: string;
  title: string;
  icon: string;
  component: () => Promise<Component>;
  /** What the page's address holds after its name, each a prop of the page. */
  holds: string[];
  /** Whether the page shows the open workspace, so that one must be open. */
  needsWorkspace: boolean;
  /** Whether the top bar has a tab for the page. */
  isTab: boolean;
  /** The steps to start with, which Help numbers. */
  steps: string[];
  /** The page's help, written in the page's folder. */
  help: HelpSection[];
}

/** The app's pages, the top bar's tabs among them in its order. */
export const PAGES: Page[] = [
  {
    name: "library",
    title: "Library",
    icon: "i-lucide-library",
    component: () => import("@/pages/library/LibraryPage.vue"),
    holds: [],
    needsWorkspace: false,
    isTab: false,
    steps: LIBRARY_STEPS,
    help: LIBRARY_HELP,
  },
  {
    name: "newworkspace",
    title: "New workspace",
    icon: "i-lucide-plus",
    component: () => import("@/pages/newworkspace/NewWorkspacePage.vue"),
    holds: ["game", "mods"],
    needsWorkspace: false,
    isTab: false,
    steps: NEW_WORKSPACE_STEPS,
    help: NEW_WORKSPACE_HELP,
  },
  {
    name: "workbench",
    title: "Code",
    icon: "i-lucide-code",
    component: () => import("@/pages/workbench/WorkbenchPage.vue"),
    holds: ["explorer", "alone", "look"],
    needsWorkspace: true,
    isTab: true,
    steps: WORKBENCH_STEPS,
    help: WORKBENCH_HELP,
  },
];

/** Returns the page of a route's name, or undefined where no page has it. */
export function findPage(name: unknown) {
  return PAGES.find((page) => page.name === name);
}

/**
 * Returns the pages the top bar has a tab for, in its order, and the first of them where the
 * settings show none.
 * @param hidden The names of the pages the settings do not show.
 */
export function listTabs(hidden: string[]) {
  const tabs = PAGES.filter((page) => page.isTab);
  const shownTabs = tabs.filter((page) => !hidden.includes(page.name));

  return shownTabs.length > 0 ? shownTabs : tabs.slice(0, 1);
}

/**
 * Returns the page a workspace opens on, from its settings: the one they name where that page has
 * a tab, else the first page that has one.
 */
export function findOpeningPage(settings: Setting[]) {
  const tabs = listTabs(findSettingValue<string[]>(settings, SettingKey.PagesSetting));
  const opensOn = findSettingValue<string>(settings, SettingKey.OpensOnSetting);

  return tabs.find((page) => page.name === opensOn) ?? tabs.at(0);
}
