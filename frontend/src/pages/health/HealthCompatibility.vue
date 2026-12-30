<script setup lang="ts">
import type { DropdownMenuItem } from "@nuxt/ui";
import { useMutation, useQuery } from "@pinia/colada";
import { groupBy, partition } from "es-toolkit";
import { computed, shallowRef } from "vue";

import LoadOrder from "@/components/LoadOrder.vue";
import OriginChip from "@/components/OriginChip.vue";
import { list, listLeftOut, plural } from "@/lib/format";
import { stateQuery } from "@/queries/workspace";
import { useWorkspaceStore } from "@/stores/workspace";
import { CheckKind, type Diagnostic, type WinnerChange } from "@services/health/models";
import { AddIgnoredPair, RemoveIgnoredPair } from "@services/health/service";
import type { Mod } from "@services/workspace/models";

import HealthDetail from "./HealthDetail.vue";
import HealthList from "./HealthList.vue";
import { openSite } from "./HealthSite.vue";

const {
  diagnostics,
  changes,
  mods,
  opened = undefined,
  dirty,
  saving,
} = defineProps<{
  diagnostics: Diagnostic[];
  /** The keys and files that change hands in the tried order. */
  changes: WinnerChange[];
  mods: Mod[];
  opened?: Diagnostic;
  /** Whether the tried order differs from the workspace's. */
  dirty: boolean;
  saving: boolean;
}>();
const emit = defineEmits<{ open: [diagnostic: Diagnostic]; save: [] }>();
/** The tried load order, as mod ids. */
const order = defineModel<string[]>("order", { required: true });
const filter = defineModel<string>("filter", { default: "" });
const checks = defineModel<string[]>("checks", { default: () => [] });

/** The kinds of check whose rows have a menu to compare, open or ignore their copies. */
const MENU_KINDS: (CheckKind | undefined)[] = [
  CheckKind.KindConflict,
  CheckKind.KindSharedLocalization,
];

const workspace = useWorkspaceStore();
const { data: state } = useQuery(stateQuery);
const guide = computed(() => state.value?.game?.guide);
const comparing = shallowRef(false);
/** What each mod would win from the others in the tried order. */
const gains = computed(() => Object.entries(groupBy(changes, (change) => change.after)));

/** describeGain returns what a mod would win, as "3 definitions and 1 file". */
function describeGain(moved: WinnerChange[]): string {
  const [files, definitions] = partition(moved, (change) => change.isFile);

  return list([
    ...(definitions.length ? [plural(definitions.length, "definition")] : []),
    ...(files.length ? [plural(files.length, "file")] : []),
  ]);
}

const { mutate: ignorePair } = useMutation({
  mutation: (pair: [string, string]) => AddIgnoredPair(pair[0], pair[1]),
});
const { mutate: stopIgnoring } = useMutation({
  mutation: (pair: [string, string]) => RemoveIgnoredPair(pair[0], pair[1]),
});
const { mutate: switchMod } = useMutation({
  mutation: (mod: string) =>
    workspace.updateMod(workspace.activeId(), mod, { leftOut: !workspace.isLeftOut(mod) }),
});
/** The mods left out of the checks. */
const leftOut = computed(() => listLeftOut(mods));

/** buildMenu builds the menu of a conflict's row, to compare, open or ignore its copies. */
function buildMenu(diagnostic: Diagnostic): DropdownMenuItem[][] {
  const copies = (diagnostic.sites ?? []).map((site) => ({
    label: `Open ${workspace.originName(site.place.origin)}'s copy in Code`,
    icon: "i-lucide-code",
    onSelect: () => openSite(site),
  }));
  const compare = diagnostic.comparable
    ? [
        {
          label: "Compare the two",
          icon: "i-lucide-diff",
          onSelect: () => {
            emit("open", diagnostic);
            comparing.value = true;
          },
        },
      ]
    : [];
  const ignores = (diagnostic.pairs ?? []).map(([first, second]) => ({
    label: `Ignore conflicts between ${workspace.originName(first)} and ${workspace.originName(second)}`,
    icon: "i-lucide-eye-off",
    onSelect: () => ignorePair([first, second]),
  }));

  return [[...compare, ...copies], ignores].filter((group) => group.length);
}
</script>

<template>
  <div class="flex h-full min-h-0 min-w-0 flex-col">
    <div class="flex min-h-12 shrink-0 items-center gap-2.5 px-4 pt-1.5">
      <span class="shrink-0 text-16 text-highlighted">Workspace compatibility</span>
      <span class="min-w-0 text-12 text-dimmed">
        {{
          dirty
            ? "Previewing another order."
            : `${guide?.hint ?? ""} Drag a mod to try another order, or switch one off to leave it out of these checks.`
        }}
      </span>
      <span class="grow" />
      <template v-if="dirty">
        <UButton
          label="Back to the workspace order"
          variant="ghost"
          color="neutral"
          class="shrink-0"
          @click="order = mods.map((mod) => mod.id)"
        />
        <UButton
          label="Save as workspace order"
          class="shrink-0"
          :loading="saving"
          @click="emit('save')"
        />
      </template>
    </div>
    <UCollapsible
      v-if="guide"
      class="mx-4 mb-2.5 shrink-0 rounded-lg border border-default bg-muted text-12"
    >
      <template #default="{ open: guiding }">
        <button
          type="button"
          class="flex w-full items-center gap-2 px-3 py-1.5 text-toned hover:text-highlighted"
        >
          <UIcon
            name="i-lucide-chevron-right"
            class="size-3.5 text-dimmed transition-transform"
            :class="guiding && 'rotate-90'"
          />
          <span class="font-medium">How the game picks a copy</span>
        </button>
      </template>
      <template #content>
        <div
          class="flex max-h-[40vh] flex-col gap-1.5 overflow-y-auto border-t border-default px-3 py-2.5 text-toned"
        >
          <p>
            <b class="font-semibold text-highlighted">Files.</b> The game and every mod are read as
            one set of folders. When two mods ship a file at the same path, only the one lower in
            the load order is read, and it replaces the whole file. {{ guide.files }}
          </p>
          <p>
            <b class="font-semibold text-highlighted">Definitions.</b> Inside a folder, the game
            reads every file, its own and all the mods', in one list sorted by file name (digits
            before capital letters before small ones; a folder's files before its subfolders'). The
            load order does not change that list, which is why mods name files 00_ or zz_.
          </p>
          <p><b class="font-semibold text-highlighted">Which copy is kept.</b> {{ guide.kept }}</p>
          <p>
            <b class="font-semibold text-highlighted">What the load order changes.</b>
            {{ guide.changes }} Health suggests a new order only where it would change the outcome.
          </p>
          <p>
            <b class="font-semibold text-highlighted">Severities.</b> Critical: a mod's copy is
            never used, a file it replaces leaves out keys still in use, a dependency is missing, or
            which copy the game keeps is not documented. Warning: a localization key several mods
            define. Info: a mod overriding the game, or a conflict between mods where the winner
            declares the other as a dependency or you ignored the pair. A declared dependency
            lowering a conflict is Health's judgment, not a game rule.
          </p>
        </div>
      </template>
    </UCollapsible>
    <div class="flex shrink-0 items-start gap-2 px-4 pb-2.5">
      <span class="me-1.5 shrink-0 text-12 leading-7 font-medium whitespace-nowrap text-muted"
        >Load order</span
      >
      <LoadOrder v-model:order="order" editable class="min-w-0" @toggle="switchMod" />
    </div>
    <p
      v-if="leftOut.length"
      class="flex shrink-0 items-center gap-1.5 px-4 pb-2.5 text-12 text-dimmed"
    >
      <UIcon name="i-lucide-eye-off" class="size-3.5 shrink-0" />
      {{ list(leftOut) }}
      {{
        leftOut.length === 1
          ? "is left out: its problems show only in its own view."
          : "are left out: their problems show only in their own views."
      }}
    </p>
    <div
      v-if="gains.length"
      class="mx-4 mb-2.5 flex shrink-0 flex-col gap-1 rounded-lg border border-default bg-muted px-3 py-2"
    >
      <div v-for="[mod, moved] in gains" :key="mod" class="flex flex-col gap-0.5">
        <span class="text-12 font-medium text-highlighted">
          {{ workspace.originName(mod) }} would then win {{ describeGain(moved) }}
        </span>
        <span class="max-h-14 overflow-auto text-11 text-dimmed">
          <span
            v-for="change in moved"
            :key="`${change.database}:${change.key}`"
            class="me-3 inline-block"
          >
            <span class="font-mono text-toned">{{ change.key }}</span>
            from {{ workspace.originName(change.before) }}
          </span>
        </span>
      </div>
    </div>
    <HealthList
      v-model:filter="filter"
      v-model:checks="checks"
      :diagnostics="diagnostics"
      empty="No two mods write the same thing, and none uses another's keys."
      :opened="opened"
      class="grow"
      @open="emit('open', $event)"
    >
      <template #trailing="{ diagnostic }">
        <span class="flex shrink-0 gap-0.75">
          <OriginChip v-for="mod in diagnostic.mods" :key="mod" :origin="mod" dot />
        </span>
        <UButton
          v-if="diagnostic.kind === CheckKind.KindIgnoredPair"
          label="Stop ignoring"
          variant="ghost"
          color="neutral"
          size="xs"
          class="shrink-0"
          @click.stop="stopIgnoring([diagnostic.mods?.[0] ?? '', diagnostic.mods?.[1] ?? ''])"
        />
        <UDropdownMenu
          v-else-if="MENU_KINDS.includes(diagnostic.kind)"
          :items="buildMenu(diagnostic)"
        >
          <UTooltip text="Compare, open or ignore">
            <UButton
              icon="i-lucide-ellipsis"
              aria-label="Compare, open or ignore"
              variant="ghost"
              color="neutral"
              size="xs"
              square
              class="shrink-0"
              @click.stop
            />
          </UTooltip>
        </UDropdownMenu>
      </template>
      <template #detail>
        <HealthDetail
          v-if="opened"
          v-model:comparing="comparing"
          :diagnostic="opened"
          :order="order"
          @preview="order = $event"
        />
        <p v-else class="p-4 text-12 text-dimmed">Select a row.</p>
      </template>
    </HealthList>
  </div>
</template>
