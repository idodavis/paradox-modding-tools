<!-- Settings' Agents and tools section: the agents the pane runs, the files they follow, what they may do unasked,
and PMT's tools for the agents you run yourself. -->
<script lang="ts">
import { shallowRef } from "vue";

import { ORIGIN_AGENT_FOLDER } from "../../stores/workspace";

// Outlasts this section being closed and opened again.
const tokenChanged = shallowRef(false);

/** TABS holds the section's tabs, each with the targets of settings.open that it shows. */
const TABS = [
  {
    label: "Agents",
    value: "agents",
    slot: "agents" as const,
    targets: ["agents", "agents.completion"],
  },
  {
    label: "Files",
    value: "files",
    slot: "files" as const,
    targets: [ORIGIN_AGENT_FOLDER, "agents.following"],
  },
  {
    label: "Permissions",
    value: "permissions",
    slot: "permissions" as const,
    targets: ["agents.allowed", "agents.shellAllowed", "agents.shellDenied"],
  },
  { label: "Outside PMT", value: "outside", slot: "outside" as const, targets: ["agents.port"] },
];

/** findAgentsTab returns the tab that shows a target of settings.open, or undefined for one no tab shows. */
export function findAgentsTab(target: string): string | undefined {
  return TABS.find((tab) => tab.targets.includes(target))?.value;
}
</script>

<script setup lang="ts">
import { useMutation, useQuery, useQueryCache } from "@pinia/colada";
import { useIntervalFn, useNow } from "@vueuse/core";
import { groupBy } from "es-toolkit";
import { computed } from "vue";

import type { Agent } from "@services/agent/models";
import * as agentApi from "@services/agent/service";
import * as mcp from "@services/mcp/service";
import { confirm, copyText } from "../../lib/feedback";
import { abbreviate, list, parseTime, splitError } from "../../lib/format";
import { accessQuery, agentsQuery, keys, nodeQuery, toolsQuery } from "../../queries";
import {
  ALLOWED,
  listChoices,
  SHELL_ALLOWED,
  SHELL_DENIED,
  toPmtTool,
  useAgentStore,
  WHOLE_KINDS,
} from "../../stores/agent";
import { useCompletionStore } from "../../stores/completion";
import { useSettingsStore } from "../../stores/settings";
import AgentLink from "../../ui/AgentLink.vue";
import AgentSignIn from "../../ui/AgentSignIn.vue";
import SettingsSection from "../../ui/SettingsSection.vue";
import AgentFilesSection from "./AgentFilesSection.vue";

/** DOTS replaces the access token in the register text shown. */
const DOTS = "••••••••";

const { highlight = "" } = defineProps<{ highlight?: string }>();
const tab = defineModel<string>("tab", { default: "agents" });
const emit = defineEmits<{
  /** A file was opened in the editor, which the dialog covers. */
  opened: [];
}>();

const cache = useQueryCache();
const agent = useAgentStore();
const completion = useCompletionStore();
const settings = useSettingsStore();
const { data: access } = useQuery(accessQuery);
const { data: agents } = useQuery(agentsQuery);
const { data: node } = useQuery(nodeQuery);
const { data: tools } = useQuery(toolsQuery);
const now = useNow({ scheduler: (tick) => useIntervalFn(tick, 1000) });

// An agent that another runs for chat is a part of that agent's card, not a
// card of its own. A card's chat is the row whose models and facts it shows,
// none for a card that only completes code.
const offered = computed(() => {
  const rows = (agents.value ?? []).filter((row) => row.version);

  return rows
    .filter((row) => !rows.some((other) => other.chat === row.id))
    .map((row) => {
      const chat = rows.find((other) => other.id === row.chat);
      const parts = chat
        ? [makePart("Tab completion", row), makePart("Chat", chat, "Add chat")]
        : [makePart("", row)];

      return {
        row,
        parts,
        line: describeCard(parts),
        chat: chat ?? (row.completion ? undefined : row),
      };
    });
});
const chats = computed(() => (agents.value ?? []).filter((row) => !row.completion));
const registrable = computed(() => (agents.value ?? []).filter((row) => row.register));
const readers = computed(() => (tools.value ?? []).filter((row) => row.readOnly));
// Each entry of the setting is the agent's id, a colon, and a kind of file work or the tool as the agent named it.
const permits = computed(() =>
  groupBy(
    settings
      .value(ALLOWED)
      .split(",")
      .filter(Boolean)
      .map((permit) => {
        const title = permit.slice(permit.indexOf(":") + 1);

        return {
          permit,
          agentId: permit.slice(0, permit.indexOf(":")),
          toolTitle:
            WHOLE_KINDS[title] ??
            tools.value?.find((row) => row.name === toPmtTool(title))?.title ??
            title,
        };
      }),
    (row) => row.agentId,
  ),
);

// The shell rules: the prefixes the user denies, then those allowed.
const shellPrefix = shallowRef("");
const shellRules = computed(() =>
  [SHELL_DENIED, SHELL_ALLOWED].flatMap((key) =>
    settings.list(key).map((prefix) => ({ key, prefix })),
  ),
);
// A prefix is one line with no comma, since a comma parts the setting's list.
const isShellPrefix = computed(
  () => !!shellPrefix.value.trim() && !/[,\n]/.test(shellPrefix.value),
);

/**
 * addShellRule adds the typed prefix to the shell commands allowed or denied,
 * by the setting's key, and takes it out of the other list.
 */
function addShellRule(key: string): void {
  const prefix = shellPrefix.value.trim();
  if (!isShellPrefix.value) return;

  settings.writeItem(key === SHELL_ALLOWED ? SHELL_DENIED : SHELL_ALLOWED, prefix, false);
  settings.writeItem(key, prefix, true);
  shellPrefix.value = "";
}

const refresh = () => cache.invalidateQueries({ key: keys.agents });
const {
  mutate: install,
  isLoading: installing,
  variables: installed,
  error: installError,
} = useMutation({ mutation: (id: string) => agentApi.InstallAgent(id), onSettled: refresh });
const installFailure = computed(() =>
  installError.value ? splitError(installError.value) : undefined,
);
const {
  mutate: installNode,
  isLoading: downloading,
  error: nodeError,
} = useMutation({ mutation: () => agentApi.InstallNode(), onSettled: refresh });

const { mutate: renewToken } = useMutation({
  mutation: () => mcp.CreateAccessToken(),
  onSuccess: () => {
    void cache.invalidateQueries({ key: accessQuery.key });
    void cache.invalidateQueries({ key: keys.agents });
    tokenChanged.value = true;
  },
});
const { mutate: uninstall } = useMutation({
  mutation: async ({ title, row }: ReturnType<typeof makePart>) => {
    const subject = title ? `${row.name}'s ${title.toLowerCase()}` : row.name;
    const confirmed = await confirm.open({
      title: `Uninstall ${subject}?`,
      body: `${subject} is deleted from PMT's folder. You can install it again.`,
      confirm: "Uninstall",
      destructive: true,
    });
    if (!confirmed) return;

    await agentApi.UninstallAgent(row.id);
  },
  onSettled: refresh,
});

// The two sets of choices kept for an agent: what a new session starts on,
// and what a quick session, the inline ask and a drafted commit message use.
const CHOICE_SETS = [
  { label: "Chat", isQuick: false },
  { label: "Quick", isQuick: true },
];

// What Settings says of an agent from its row: the words where the row has
// the thing, and the words where it lacks it. Blank words say nothing.
const FACTS: { has: (row: Agent) => boolean; hasText: string; lacksText: string }[] = [
  {
    has: (row) => !!row.steers,
    hasText: "Takes a message into the turn it is working on",
    lacksText: "A message sent while it works waits until the turn ends",
  },
  {
    has: (row) => !!row.guards,
    hasText: "Refuses changes to the game's files and external mods by its own rules",
    lacksText:
      "Has no rules of its own for read-only folders: PMT refuses what it asks to change there",
  },
  {
    has: (row) => !row.bypasses?.length,
    hasText: "",
    lacksText: "Has modes that ask PMT nothing, each behind a confirm",
  },
];

/** describeCard returns the line under a card's name: each part's state, the first dot. */
function describeCard(parts: ReturnType<typeof makePart>[]): { text: string; dot: string } {
  const text = parts
    .map((part) => (part.title ? `${part.title}: ${part.line.text}` : part.line.text))
    .join(" · ");

  return { text, dot: parts.find((part) => part.line.dot)?.line.dot ?? "" };
}

/** describeModels returns the models a chat agent's new and quick sessions start on, once a session listed them. */
function describeModels(row: Agent): string {
  const model = agent.offeredOptions[row.id]?.find((option) => option.category === "model");
  if (!model) return "";

  return CHOICE_SETS.map((choiceSet) => {
    const value = String(
      agent.resolveKeptChoices(row.id, choiceSet.isQuick)[model.configId] ?? model.currentValue,
    );

    return `${choiceSet.label} ${listChoices(model).find((choice) => choice.value === value)?.name ?? value}`;
  }).join(" · ");
}

/**
 * listFacts returns what an agent supports and what it lacks, as lines: one
 * for each fact of its row, then what it never sends.
 */
function listFacts(row: Agent): { text: string; isLack: boolean }[] {
  const facts = FACTS.map((fact) => ({
    text: fact.has(row) ? fact.hasText : fact.lacksText,
    isLack: !fact.has(row),
  }));
  const unsent = row.missingFeatures?.length
    ? [{ text: `Sends no ${list(row.missingFeatures)}`, isLack: true }]
    : [];

  return [...facts, ...unsent].filter((fact) => fact.text);
}

/**
 * makePart returns one part of an agent's card: its line and the label of the
 * button that installs or updates it, if it needs one, after the part's title.
 * A missing part's button reads Install, or the given words alone.
 */
function makePart(title: string, row: Agent, missingLabel?: string) {
  const prefix = title ? `${title}: ` : "";
  let button: string | undefined;
  if (!row.installed) button = missingLabel ?? `${prefix}Install`;
  else if (row.installed !== row.version) button = `${prefix}Update to ${row.version}`;

  return { title, row, line: describeAgent(row), button };
}

/**
 * describeAgent returns the line under an agent's name: its install progress,
 * the state of its completion or of its sessions, or its install.
 */
function describeAgent(row: Agent): { text: string; dot: string } {
  if (isInstalling(row)) {
    const started = parseTime(row.installing) ?? now.value;
    // The clock ticks once a second, so it can read just before the start.
    const seconds = Math.max(0, Math.round((now.value.getTime() - started.getTime()) / 1000));

    return {
      text: `${row.installed ? "Updating to" : "Installing"} ${row.version} with npm · ${seconds} s`,
      dot: "",
    };
  }

  if (row.completion && completion.state === "sign-in")
    return { text: "Needs sign-in", dot: "bg-warning" };
  if (row.completion && completion.state === "ready")
    return { text: "Signed in", dot: "bg-success" };
  if (row.completion && completion.state === "error")
    return { text: completion.error, dot: "bg-error" };
  const live = agent.sessions.filter((session) => session.agent.id === row.id);
  if (live.some((session) => session.state === "sign-in"))
    return { text: "Needs sign-in", dot: "bg-warning" };
  if (live.some((session) => session.state === "idle" || session.state === "running"))
    return { text: "Signed in", dot: "bg-success" };
  if (!row.installed)
    return { text: `Not installed; version ${row.version} is available`, dot: "" };

  return row.installed === row.version
    ? { text: `Version ${row.installed}, installed`, dot: "" }
    : { text: `Version ${row.installed}; ${row.version} is out`, dot: "bg-primary" };
}

/** isRunning reports whether one of an agent's sessions has its program running here, which keeps its files. */
function isRunning(row: Agent): boolean {
  return agent.sessions.some((session) => session.agent.id === row.id && session.state !== "ended");
}

/** isInstalling reports whether npm is installing an agent, as Go's list says or this view just asked. */
function isInstalling(row: Agent): boolean {
  return !!parseTime(row.installing) || (installing.value && installed.value === row.id);
}

/** mask returns a register text with the access token shown as dots. */
function mask(text: string): string {
  return access.value?.accessToken ? text.replaceAll(access.value.accessToken, DOTS) : text;
}
</script>

<template>
  <UTabs
    :model-value="tab"
    :items="TABS"
    variant="link"
    :ui="{ root: 'gap-4', content: 'flex flex-col gap-5' }"
    @update:model-value="(value) => (tab = String(value))"
  >
    <template #agents>
      <div
        v-if="!node?.path"
        class="flex items-center gap-3 rounded-md border border-default bg-muted px-3 py-2.5"
      >
        <UIcon name="i-lucide-circle-alert" class="size-5 shrink-0 text-warning" />
        <span class="flex min-w-0 grow flex-col gap-0.5">
          <span class="text-13 font-medium">Node</span>
          <span class="text-12 text-toned">
            {{ node?.system ? `Your system has Node ${node.system}.` : "Your system has no Node." }}
            These agents need 22 or newer. Download Node needs no admin rights: it goes into PMT's
            folder, checked against nodejs.org's published sums.
          </span>
          <span v-if="nodeError" class="text-12 text-error">{{ nodeError.message }}</span>
        </span>
        <UButton label="Download Node" :loading="downloading" @click="installNode()" />
      </div>
      <p v-else class="flex items-center gap-2 text-12 text-dimmed">
        <UIcon name="i-lucide-check" class="size-4 shrink-0 text-success" />
        {{
          node.own
            ? "Node downloaded by PMT into its own folder."
            : `Your system's Node ${node.system}.`
        }}
        Each agent installs into PMT's own folder; nothing changes on your system.
      </p>
      <section
        class="flex flex-col divide-y divide-default rounded-md border border-default bg-muted"
      >
        <UCollapsible v-for="{ row, parts, line, chat } in offered" :key="row.id">
          <template #default="{ open }">
            <div class="flex cursor-pointer items-center gap-3 px-3 py-2.5 hover:bg-elevated">
              <UAvatar :text="abbreviate(row.name)" size="sm" class="rounded-md" />
              <span class="flex min-w-0 grow flex-col gap-0.5">
                <span class="text-13 font-medium">{{ row.name }}</span>
                <span class="flex items-center gap-1.5 text-12 text-dimmed">
                  <span v-if="line.dot" class="size-1.5 rounded-full" :class="line.dot" />
                  <span class="truncate">{{ line.text }}</span>
                </span>
              </span>
              <span v-if="chat" class="text-12 text-dimmed">{{ describeModels(chat) }}</span>
              <template v-for="part in parts" :key="part.row.id">
                <UButton
                  v-if="part.button"
                  :label="part.button"
                  :disabled="!node?.path"
                  :loading="isInstalling(part.row)"
                  @click.stop="install(part.row.id)"
                />
              </template>
              <UIcon
                :name="open ? 'i-lucide-chevron-down' : 'i-lucide-chevron-right'"
                class="size-4 text-dimmed"
              />
            </div>
          </template>
          <template #content>
            <div class="flex flex-col gap-3 px-3 ps-14 pb-3">
              <template v-for="part in parts" :key="part.row.id">
                <div class="flex items-center gap-3">
                  <span v-if="part.title" class="w-28 text-12 font-medium">{{ part.title }}</span>
                  <span class="min-w-0 grow truncate text-12 text-dimmed">{{
                    part.line.text
                  }}</span>
                  <UButton
                    v-if="part.row.completion && completion.state === 'error'"
                    label="Try again"
                    icon="i-lucide-refresh-cw"
                    @click="completion.restart()"
                  />
                  <UTooltip
                    v-if="part.row.installed"
                    :text="isRunning(part.row) ? 'Close its sessions first' : undefined"
                  >
                    <UButton
                      label="Uninstall"
                      icon="i-lucide-trash-2"
                      color="error"
                      variant="ghost"
                      :disabled="isInstalling(part.row) || isRunning(part.row)"
                      @click="uninstall(part)"
                    />
                  </UTooltip>
                </div>
                <AgentSignIn
                  v-if="part.row.completion && completion.state === 'sign-in'"
                  :methods="completion.methods"
                  @choose="completion.signIn"
                  @done="completion.restart()"
                />
                <AgentLink
                  v-if="part.row.completion && completion.link"
                  :agent="row.name"
                  :message="completion.link.message"
                  :url="completion.link.url"
                  @answer="completion.answer"
                />
              </template>
              <template v-if="chat">
                <div
                  v-for="choiceSet in CHOICE_SETS"
                  :key="choiceSet.label"
                  class="flex items-center gap-2 text-12"
                >
                  <span class="w-10 shrink-0 text-dimmed">{{ choiceSet.label }}</span>
                  <USelect
                    v-for="option in agent.offeredOptions[chat.id] ?? []"
                    :key="option.configId"
                    :model-value="
                      String(
                        agent.resolveKeptChoices(chat.id, choiceSet.isQuick)[option.configId] ??
                          option.currentValue,
                      )
                    "
                    :items="
                      listChoices(option).map((choice) => ({
                        label: choice.name,
                        value: choice.value,
                      }))
                    "
                    :aria-label="`${choiceSet.label}: ${option.name}`"
                    size="xs"
                    class="w-44"
                    @update:model-value="
                      (value) =>
                        agent.choose(chat.id, choiceSet.isQuick, option.configId, String(value))
                    "
                  />
                  <span v-if="!agent.offeredOptions[chat.id]" class="text-dimmed">
                    Start a session with {{ chat.name }} once, and its models are listed here.
                  </span>
                </div>
                <ul class="flex flex-col gap-0.5 text-12">
                  <li
                    v-for="fact in listFacts(chat)"
                    :key="fact.text"
                    class="flex items-center gap-1.5 text-toned"
                  >
                    <UIcon
                      :name="fact.isLack ? 'i-lucide-minus' : 'i-lucide-check'"
                      class="size-3.5 shrink-0"
                      :class="fact.isLack ? 'text-dimmed' : 'text-success'"
                    />{{ fact.text }}
                  </li>
                </ul>
              </template>
              <UAlert
                v-if="installFailure && parts.some((part) => installed === part.row.id)"
                color="error"
                variant="subtle"
                icon="i-lucide-circle-x"
                orientation="horizontal"
                :title="installFailure[0]"
                :actions="[
                  {
                    label: 'Copy',
                    icon: 'i-lucide-copy',
                    color: 'neutral',
                    variant: 'outline',
                    onClick: () => copyText(installError?.message ?? '', 'The error'),
                  },
                ]"
              >
                <template v-if="installFailure[1]" #description>
                  <pre
                    class="max-h-40 overflow-y-auto font-mono text-11 leading-4.5 whitespace-pre-wrap"
                    >{{ installFailure[1] }}</pre>
                </template>
              </UAlert>
            </div>
          </template>
        </UCollapsible>
      </section>
      <SettingsSection section="agents" :keys="['agents.completion']" :highlight="highlight" />
      <p class="text-12 text-dimmed">
        Each agent signs in to its own account when a session first needs it, and PMT never sees it.
      </p>
    </template>

    <template #files>
      <SettingsSection section="agents" :keys="['agents.following']" :highlight="highlight" />
      <AgentFilesSection @opened="emit('opened')" />
    </template>

    <template #permissions>
      <div id="setting-agents.allowed" class="flex flex-col gap-1.5">
        <span class="text-12 text-dimmed">
          These hold in every workspace. PMT's tools that only read are always allowed, so an agent
          never waits on you for them:
        </span>
        <div class="flex flex-wrap gap-1.5">
          <UBadge
            v-for="tool in readers"
            :key="tool.name"
            :label="tool.title"
            color="neutral"
            variant="subtle"
          />
        </div>
      </div>
      <section
        v-for="row in chats"
        :key="row.id"
        class="grid grid-cols-2 rounded-md border border-default bg-muted *:min-w-0"
      >
        <div class="col-span-2 flex h-10 items-center gap-2 border-b border-default px-3">
          <UAvatar :text="abbreviate(row.name)" size="xs" class="rounded-sm" />
          <span class="text-13 font-semibold">{{ row.name }}</span>
        </div>
        <div class="flex flex-col gap-1.5 px-3 py-2.5">
          <span class="text-12 font-semibold text-toned">Allowed without asking</span>
          <div
            v-for="permit in permits[row.id] ?? []"
            :key="permit.permit"
            class="flex items-center gap-2 border-b border-default py-1 last:border-b-0"
          >
            <span class="min-w-0 grow truncate text-12">{{ permit.toolTitle }}</span>
            <UButton
              label="Remove"
              icon="i-lucide-trash-2"
              color="error"
              variant="ghost"
              size="sm"
              @click="settings.writeItem(ALLOWED, permit.permit, false)"
            />
          </div>
          <span v-if="!permits[row.id]" class="text-12 text-dimmed">
            Nothing yet. Choose Always allow when {{ row.name }} asks, and it is listed here.
          </span>
        </div>
        <div
          :id="row.shellRules ? 'setting-agents.shellAllowed' : undefined"
          class="flex flex-col gap-1.5 border-s border-default px-3 py-2.5"
        >
          <span class="text-12 font-semibold text-toned">Shell commands, by how they start</span>
          <template v-if="row.shellRules">
            <form class="flex items-center gap-2" @submit.prevent="addShellRule(SHELL_ALLOWED)">
              <UInput
                v-model="shellPrefix"
                placeholder="How the command starts, such as git status"
                aria-label="How the command starts"
                class="min-w-0 grow font-mono"
              />
              <UButton
                type="submit"
                label="Allow"
                icon="i-lucide-check"
                :disabled="!isShellPrefix"
              />
              <UButton
                label="Refuse"
                icon="i-lucide-ban"
                color="error"
                variant="soft"
                :disabled="!isShellPrefix"
                @click="addShellRule(SHELL_DENIED)"
              />
            </form>
            <div
              v-for="rule in shellRules"
              :key="rule.key + rule.prefix"
              class="flex items-center gap-2 border-b border-default py-1 last:border-b-0"
            >
              <UBadge
                :label="rule.key === SHELL_ALLOWED ? 'Allowed' : 'Refused'"
                :color="rule.key === SHELL_ALLOWED ? 'success' : 'error'"
                variant="subtle"
                class="w-16 justify-center"
              />
              <span class="min-w-0 grow truncate font-mono text-12">{{ rule.prefix }}</span>
              <UButton
                label="Remove"
                icon="i-lucide-trash-2"
                color="error"
                variant="ghost"
                size="sm"
                @click="settings.writeItem(rule.key, rule.prefix, false)"
              />
            </div>
            <span class="text-11 text-dimmed"
              >A command that names the game's folder or an external mod's is always asked.</span
            >
          </template>
          <span v-else class="flex items-center gap-1.5 text-12 text-dimmed">
            <UIcon name="i-lucide-minus" class="size-3.5 shrink-0" />
            Not applied: {{ row.name }} takes no shell rules from PMT, so it asks before each
            command.
          </span>
        </div>
      </section>
    </template>

    <template #outside>
      <SettingsSection section="agents" :keys="['agents.port']" :highlight="highlight" />
      <section class="grid grid-cols-[260px_minmax(0,1fr)] gap-8 border-b border-accented pb-5">
        <div class="min-w-0">
          <h2 class="text-13 font-semibold">Token</h2>
          <p class="mt-0.75 text-12 leading-4.5 text-dimmed">
            Kept in PMT's config folder. An agent sends it with every request.
          </p>
        </div>
        <div class="flex items-center gap-2 self-start">
          <UInput :model-value="DOTS + DOTS" readonly class="w-48 font-mono" />
          <UButton
            label="Copy"
            icon="i-lucide-copy"
            @click="copyText(access?.accessToken ?? '', 'The token')"
          />
          <UButton
            label="New token"
            icon="i-lucide-refresh-cw"
            variant="ghost"
            @click="renewToken()"
          />
        </div>
      </section>
      <section class="flex flex-col gap-2.5">
        <h2 class="text-13 font-semibold">Register PMT with an agent you run yourself</h2>
        <p class="text-12 text-dimmed">
          Once for each agent, in any terminal or its own settings file. Each carries this
          computer's port and token, so after New token you register again. Sessions in the agent
          pane need none of this.
        </p>
        <div v-for="row in registrable" :key="row.id" class="flex flex-col gap-1">
          <span class="text-12 font-medium">{{ row.name }}</span>
          <div class="flex items-start gap-2 rounded-md border border-default bg-muted px-3 py-2">
            <pre
              class="min-w-0 grow font-mono text-11 leading-4.5 whitespace-pre-wrap text-toned"
            ><span
                  v-if="row.registerNote"
                  class="text-dimmed"
                >{{ row.registerNote }}
</span>{{ mask(row.register ?? "") }}</pre>
            <UButton
              icon="i-lucide-copy"
              variant="ghost"
              size="xs"
              square
              :aria-label="`Copy ${row.name}'s text`"
              @click="copyText(row.register ?? '', `${row.name}'s text`)"
            />
          </div>
        </div>
        <p v-if="tokenChanged" class="text-12 text-warning">
          The token changed: register PMT again with each agent you run yourself.
        </p>
      </section>
    </template>
  </UTabs>
</template>
