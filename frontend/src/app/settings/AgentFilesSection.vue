<!-- Settings' Files tab: the open workspace's agent folder, and every file its agents follow, by where it lives, with
what each agent does with it. -->
<script setup lang="ts">
import { useMutation, useQuery } from "@pinia/colada";
import { groupBy } from "es-toolkit";
import { computed, shallowRef } from "vue";

import { FileState, type File } from "@services/agent/models";
import { ShowFolder } from "@services/app/service";
import * as workspaceApi from "@services/workspace/service";
import { compare } from "@/app/commands";
import ColorPicker from "@/components/ColorPicker.vue";
import FileSelector from "@/components/FileSelector.vue";
import { agentFilesQuery, agentsQuery } from "@/queries/agent";
import { createAgentFile, FILE_STATES } from "@/stores/agent";
import { useEditorStore } from "@/stores/editor";
import { ORIGIN_AGENT_FOLDER, useWorkspaceStore } from "@/stores/workspace";

const emit = defineEmits<{
  /** A file was opened in the editor, which the dialog covers. */
  opened: [];
}>();

const workspace = useWorkspaceStore();
const editor = useEditorStore();
const { data: listed } = useQuery(() => ({ ...agentFilesQuery, enabled: workspace.isOpen() }));
const { data: agents } = useQuery(agentsQuery);
const chats = computed(() => (agents.value ?? []).filter((row) => !row.completion));
const skill = computed(() => chats.value[0]?.skeletons?.find((skeleton) => skeleton.inMods));
const active = computed(() => (workspace.isOpen() ? workspace.active() : undefined));
const byOrigin = computed(() => groupBy(listed.value ?? [], (file) => file.place.origin));
// The layers in the order an agent takes them: the user's home, the agent folder, then each mod.
const layers = computed(() => [
  {
    origin: "",
    title: "Personal",
    note: "Each agent's own file in your home folder, for every workspace",
  },
  { origin: ORIGIN_AGENT_FOLDER, title: "This workspace", note: "The agent folder", canMake: true },
  ...workspace
    .listMods()
    .filter((mod) => !mod.broken)
    .map((mod) => ({
      origin: mod.id,
      title: mod.descriptor.name,
      note: mod.external ? "External mod, read only: an agent never follows its files" : "Your mod",
      canMake: !mod.external,
    })),
]);
const skillName = shallowRef("");

const { mutate: open } = useMutation({
  mutation: async (path: string) => {
    editor.show(await workspaceApi.Locate(path));
    emit("opened");
  },
});
const { mutate: make } = useMutation({
  mutation: async (path: string) => {
    await workspaceApi.CreateFile(path);
    open(path);
  },
});
const { mutate: create } = useMutation({
  mutation: async ({ origin, name }: { origin: string; name: string }) => {
    editor.show(
      name && skill.value
        ? await createAgentFile(skill.value, name, origin)
        : await workspaceApi.CreateAgentFile(origin, "AGENTS.md", ""),
    );
    skillName.value = "";
    emit("opened");
  },
});
const { mutate: move } = useMutation({
  mutation: async (file: File) => {
    const held = listed.value?.find((other) => other.place.path === file.target);
    if (!held) return workspaceApi.Rename(file.place.path, file.target);

    compare(held.place, file.place);
    emit("opened");
  },
});

/** listChips returns a file's chip for each agent its states name, in the order Settings lists the agents. */
function listChips(file: File) {
  return chats.value
    .filter((row) => file.states && row.id in file.states)
    .map((row) => {
      const state = FILE_STATES[file.states?.[row.id] ?? FileState.StateUnseen];

      return {
        id: row.id,
        label: `${row.name} · ${file.place.missing ? "none yet" : state.label}`,
        color: state.color,
      };
    });
}

/** describeFile returns the words of a file's row: its path, its skills after a skill folder's name. */
function describeFile(file: File): string {
  const path = file.place.relativePath || file.place.path;

  return file.skills?.length ? `${path} · ${file.skills.join(", ")}` : path;
}
</script>

<template>
  <p v-if="!active" class="text-13 text-dimmed">
    Open a workspace to see the files its agents follow.
  </p>
  <template v-else>
    <section class="grid grid-cols-[260px_minmax(0,1fr)] gap-8 border-b border-accented pb-5">
      <div class="min-w-0">
        <h2 class="text-13 font-semibold">Agent folder</h2>
        <p class="mt-0.75 text-12 leading-4.5 text-dimmed">
          Where this workspace's agents start and keep their plans, scripts and notes. The explorer
          lists it above your mods, as {{ workspace.originName(ORIGIN_AGENT_FOLDER) }}.
        </p>
      </div>
      <div class="flex min-w-0 flex-col gap-5">
        <div class="flex min-w-0 flex-col gap-3">
          <h3 class="flex items-baseline gap-2.5 text-13 font-semibold">
            Location
            <span class="text-12 font-normal text-dimmed"
              >PMT makes the folder when an agent first starts.</span
            >
          </h3>
          <div class="flex min-w-0 items-center gap-2">
            <FileSelector
              :path="active.agentFolder"
              folder
              :filter="[]"
              class="min-w-0 grow"
              @update:path="workspace.update({ ...active.record, agentFolder: $event })"
            />
            <UTooltip
              v-if="active.agentFolder !== active.defaultAgentFolder"
              :text="active.defaultAgentFolder"
            >
              <UButton
                label="Use the default"
                @click="workspace.update({ ...active.record, agentFolder: '' })"
              />
            </UTooltip>
          </div>
          <p class="text-12 text-dimmed">
            Another folder leaves the files in this one where they are. It cannot be inside a mod,
            where the game would load what agents write.
          </p>
        </div>
        <ColorPicker
          :model-value="active.record.agentFolderColor"
          :items="workspace.listSwatches()"
          note="The folder's color in the explorer."
          @update:model-value="workspace.update({ ...active.record, agentFolderColor: $event })"
        />
      </div>
    </section>

    <div class="flex flex-wrap items-center gap-x-4 gap-y-1 text-12 text-dimmed">
      <span v-for="(state, key) in FILE_STATES" :key="key" class="flex items-center gap-1.5">
        <UBadge :label="state.label" :color="state.color" variant="subtle" size="sm" />{{
          state.legend
        }}
      </span>
    </div>

    <section
      v-for="layer in layers"
      :key="layer.origin"
      class="rounded-md border border-default bg-muted"
    >
      <div
        class="flex h-10 items-center gap-2 px-3"
        :class="byOrigin[layer.origin] && 'border-b border-default'"
      >
        <UIcon v-if="!layer.origin" name="i-lucide-user" class="size-4 shrink-0 text-dimmed" />
        <span
          v-else
          class="size-2 shrink-0 rounded-full"
          :style="{ background: workspace.originColor(layer.origin) }"
        />
        <span class="text-13 font-semibold">{{ layer.title }}</span>
        <span class="min-w-0 truncate text-12 text-dimmed">{{ layer.note }}</span>
        <span class="grow" />
        <template v-if="layer.canMake">
          <UButton
            label="New instructions"
            icon="i-lucide-plus"
            variant="ghost"
            size="sm"
            @click="create({ origin: layer.origin, name: '' })"
          />
          <UPopover>
            <UButton label="New skill" icon="i-lucide-plus" variant="ghost" size="sm" />
            <template #content>
              <form
                class="flex items-center gap-2 p-2"
                @submit.prevent="
                  skillName.trim() && create({ origin: layer.origin, name: skillName.trim() })
                "
              >
                <UInput
                  v-model="skillName"
                  placeholder="The skill's name"
                  aria-label="The skill's name"
                  autofocus
                />
                <UButton type="submit" label="Make it" :disabled="!skillName.trim()" />
              </form>
            </template>
          </UPopover>
        </template>
      </div>
      <div
        v-for="file in byOrigin[layer.origin] ?? []"
        :key="file.place.path"
        class="border-b border-default last:border-b-0"
      >
        <div class="grid grid-cols-[16px_minmax(0,1fr)_auto_auto] items-center gap-3 px-3 py-1.5">
          <UIcon
            :name="file.place.isDir ? 'i-lucide-sparkles' : 'i-lucide-file-text'"
            class="size-4 text-dimmed"
          />
          <span class="truncate font-mono text-12" :class="file.place.missing && 'text-dimmed'">
            {{ describeFile(file) }}
          </span>
          <span class="flex flex-wrap gap-1">
            <UBadge
              v-for="chip in listChips(file)"
              :key="chip.id"
              :label="chip.label"
              :color="file.place.missing ? 'neutral' : chip.color"
              variant="subtle"
              size="sm"
            />
          </span>
          <span class="flex justify-end gap-1">
            <UButton
              v-if="file.target && !file.place.isDir"
              label="Move to this workspace"
              variant="ghost"
              size="sm"
              @click="move(file)"
            />
            <UButton
              v-if="file.place.missing"
              label="Make it"
              size="sm"
              @click="make(file.place.path)"
            />
            <UButton
              v-else-if="file.place.isDir"
              label="Open folder"
              size="sm"
              @click="ShowFolder(file.place.path)"
            />
            <UButton v-else label="Open" size="sm" @click="open(file.place.path)" />
          </span>
        </div>
        <div
          v-if="file.warning"
          class="mx-3 ms-10 mb-2 flex items-center gap-2 rounded-md bg-warning/10 px-2.5 py-1.5 text-12"
        >
          <UIcon name="i-lucide-triangle-alert" class="size-4 shrink-0 text-warning" />
          <span class="grow">{{ file.warning }}</span>
          <UButton
            v-if="file.target && file.place.isDir"
            label="Move to .agents/skills"
            size="xs"
            @click="move(file)"
          />
        </div>
      </div>
    </section>
  </template>
</template>
