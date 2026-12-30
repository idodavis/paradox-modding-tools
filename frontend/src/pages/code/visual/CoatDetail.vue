<script setup lang="ts">
import { useMutation } from "@pinia/colada";
import { Clipboard } from "@wailsio/runtime";
import { computed } from "vue";

import OriginChip from "@/components/OriginChip.vue";
import { confirm } from "@/lib/feedback";
import { ask, type Model } from "@/pages/code/editor/models";
import { useEditorStore } from "@/stores/editor";
import { useWorkspaceStore } from "@/stores/workspace";
import type { Edit } from "@services/workspace/models";
import type { Coat } from "@services/visual/models";
import * as visual from "@services/visual/service";

import { listMods } from "./coat";
import CoatLayers from "./CoatLayers.vue";

const { model, coat } = defineProps<{ model: Model; coat: Coat | null }>();
const emit = defineEmits<{ edit: [question: () => Promise<Edit[] | null>] }>();

const editorStore = useEditorStore();
const workspaceStore = useWorkspaceStore();

const mods = computed(() =>
  listMods(workspaceStore.listOwnMods()).map(({ label, value }) => ({
    label,
    onSelect: () => copyCoat(value),
  })),
);
const actions = computed(() => [
  {
    label: "Copy for the game",
    tooltip: "Copy this coat's script for the game's designer",
    icon: "i-lucide-copy",
    color: "neutral" as const,
    onClick: () => copyScript(),
  },
  ...(model.place.readOnly
    ? []
    : [
        {
          label: "Paste from the game",
          tooltip: "Replace this coat with the game designer's copy",
          icon: "i-lucide-clipboard-paste",
          color: "neutral" as const,
          onClick: () => emit("edit", pasteScript),
        },
        {
          label: "Delete the coat",
          tooltip: "Delete this coat from the file",
          icon: "i-lucide-trash-2",
          color: "error" as const,
          onClick: () => void deleteCoat(),
        },
      ]),
]);

const { mutate: copyCoat } = useMutation({
  mutation: (modId: string) =>
    ask(model.model, () => visual.CopyCoat(model.place.path, coat?.key ?? "", modId)),
  onSuccess: (place) => editorStore.show(place),
});
const { mutate: copyScript } = useMutation({
  mutation: async () =>
    Clipboard.SetText(
      await ask(model.model, () => visual.ReadCoatScript(model.place.path, coat?.key ?? "")),
    ),
});

async function pasteScript(): Promise<Edit[] | null> {
  return visual.PasteCoat(model.place.path, coat?.key ?? "", await Clipboard.Text());
}

async function deleteCoat(): Promise<void> {
  if (!coat) return;

  const isConfirmed = await confirm.open({
    title: "Delete the coat",
    body: `${coat.key} is removed from the file.`,
    confirm: "Delete",
    destructive: true,
  });
  if (isConfirmed) emit("edit", () => visual.RemoveBlock(model.place.path, coat.range));
}
</script>

<template>
  <aside class="flex min-h-0 min-w-0 flex-1 flex-col bg-muted text-(length:--code-ui-font)">
    <div class="flex flex-col gap-1.5 border-b border-default px-4 pt-3.5 pb-3">
      <div class="flex flex-wrap items-center gap-2">
        <UBadge label="Coat of arms" color="neutral" variant="subtle" size="sm" />
        <OriginChip :origin="model.place.origin" />
        <span class="grow" />
        <template v-if="coat">
          <UTooltip v-for="action in actions" :key="action.icon" :text="action.tooltip">
            <UButton
              :icon="action.icon"
              :aria-label="action.label"
              variant="ghost"
              :color="action.color"
              size="xs"
              square
              @click="action.onClick"
            />
          </UTooltip>
          <UDropdownMenu v-if="model.place.readOnly" :items="mods">
            <UButton label="Edit a copy" icon="i-lucide-copy-plus" size="xs" />
          </UDropdownMenu>
        </template>
      </div>
      <span class="font-mono text-16 leading-5.5 font-semibold break-all text-highlighted">
        {{ model.place.relativePath }}
      </span>
    </div>
    <CoatLayers v-if="coat" :model="model" :coat="coat" @edit="emit('edit', $event)" />
  </aside>
</template>
