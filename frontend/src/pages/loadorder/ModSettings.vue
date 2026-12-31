<script setup lang="ts">
import { useMutation, useQuery } from "@pinia/colada";
import { computed, ref, shallowRef } from "vue";

import ColorPicker from "@/components/ColorPicker.vue";
import FileSelector from "@/components/FileSelector.vue";
import TermInfo from "@/components/TermInfo.vue";
import { describePicture } from "@/lib/format";
import { listingQuery, writeListing } from "@/queries/publish";
import { headerQuery } from "@/queries/workspace";
import { useWorkspaceStore } from "@/stores/workspace";
import type { Era, Mod as ModRecord } from "@services/app/models";
import * as app from "@services/app/service";
import * as publish from "@services/publish/service";
import type { Mod } from "@services/workspace/models";
import * as workspaceApi from "@services/workspace/service";

const { mod } = defineProps<{ mod: Mod }>();

const HEADING = "flex items-baseline gap-2.5 text-13 font-semibold";

const workspace = useWorkspaceStore();
const publishPage = computed(() => ({
  name: "publish" as const,
  params: { id: workspace.activeId() },
}));

const { mutate: update } = useMutation({
  mutation: (changes: Partial<ModRecord>) =>
    workspace.updateMod(workspace.activeId(), mod.id, changes),
});
const { mutate: setExternal } = useMutation({
  mutation: (external: boolean) => workspaceApi.SetExternal(workspace.activeId(), mod.id, external),
});
const { mutate: showFolder } = useMutation({ mutation: () => app.ShowFolder(mod.dir) });

const { data: listing } = useQuery(() => ({
  ...listingQuery({ modId: mod.id, key: "" }),
  enabled: workspace.isOpen(),
}));
const { mutate: rename } = useMutation({
  mutation: (title: string) => writeListing({ modId: mod.id, key: "" }, { title }),
});
const item = shallowRef("");
const { mutate: link, isLoading: linking } = useMutation({
  mutation: (text: string) => publish.LinkItem(mod.id, "", text),
  onSuccess: () => (item.value = ""),
});

const { data: header } = useQuery(() => ({
  ...headerQuery(mod.thumbnail),
  enabled: workspace.isOpen() && !!mod.thumbnail,
}));

const eras = computed(() => mod.calendar.eras ?? []);
const months = computed(() =>
  Array.from({ length: 12 }, (_, index) => mod.calendar.months?.[index] ?? ""),
);
const newEra = ref<Era>({ name: "", year: 0 });

function updateEras(next: Era[]): void {
  update({ calendar: { ...mod.calendar, eras: next } });
}

function updateEra(index: number, changes: Partial<Era>): void {
  updateEras(eras.value.map((era, place) => (place === index ? { ...era, ...changes } : era)));
}

function addEra(): void {
  updateEras([...eras.value, { name: newEra.value.name.trim(), year: newEra.value.year }]);
  newEra.value = { name: "", year: 0 };
}

/** Renames a month. With all twelve blank, the mod has the game's own. */
function updateMonth(index: number, text: string): void {
  const next = months.value.with(index, text);
  update({ calendar: { ...mod.calendar, months: next.some(Boolean) ? next : [] } });
}
</script>

<template>
  <div class="flex flex-col gap-5">
    <UFormField
      :description="
        mod.workshop
          ? 'Always on for a Workshop copy: Steam writes over changes to it.'
          : 'Read-only, and never published.'
      "
      orientation="horizontal"
      :ui="{ root: 'px-0' }"
    >
      <template #label>
        <span class="flex items-center gap-2">External Mod <TermInfo term="external mod" /></span>
      </template>
      <USwitch
        :model-value="mod.external"
        :disabled="mod.workshop"
        :checked-icon="mod.workshop ? 'i-lucide-lock' : undefined"
        @update:model-value="setExternal"
      />
    </UFormField>
    <UFormField label="Name">
      <UInput
        :model-value="listing?.title"
        :model-modifiers="{ lazy: true }"
        :disabled="!listing"
        class="w-full"
        @update:model-value="rename(`${$event}`)"
      />
    </UFormField>
    <UFormField label="Folder">
      <FileSelector :path="mod.dir" :filter="[]" folder @update:path="update({ dir: $event })" />
      <UButton
        label="Open folder"
        icon="i-lucide-folder"
        class="mt-2"
        :disabled="mod.broken"
        @click="showFolder()"
      />
    </UFormField>
    <UFormField label="Workshop Item">
      <div class="flex gap-2">
        <template v-if="listing?.workshopId">
          <UInput :model-value="listing.workshopId" readonly class="grow font-mono" />
          <UButton
            label="Unlink"
            color="error"
            variant="ghost"
            :loading="linking"
            @click="link('')"
          />
        </template>
        <form v-else class="flex grow gap-2" @submit.prevent="link(item)">
          <UInput
            v-model="item"
            placeholder="The item's id or its address"
            class="grow font-mono"
          />
          <UButton
            type="submit"
            label="Link"
            :disabled="!listing || !item.trim()"
            :loading="linking"
          />
        </form>
        <UButton label="Open Publish" :to="publishPage" />
      </div>
    </UFormField>
    <ColorPicker
      :model-value="mod.color"
      :items="workspace.listSwatches()"
      note="It stays with the mod wherever the mod stands."
      @update:model-value="update({ color: $event })"
    />
    <section class="flex flex-col items-start gap-1.5">
      <h3 :class="HEADING">
        Thumbnail
        <span class="text-12 font-normal text-dimmed">In the launcher, on Steam and in PMT</span>
      </h3>
      <span class="max-w-full truncate font-mono text-12 text-toned" :title="mod.thumbnail">{{
        mod.thumbnail || "No thumbnail"
      }}</span>
      <span v-if="header" class="text-12 text-dimmed">{{ describePicture(header) }}</span>
      <UButton label="Change in Publish" :to="publishPage" />
    </section>
    <section class="flex flex-col gap-3">
      <h3 :class="HEADING">
        Calendar
        <span class="text-12 font-normal text-dimmed">Shows event dates as in-game years</span>
      </h3>
      <div v-for="(era, index) in eras" :key="index" class="flex items-end gap-2.5">
        <UFormField label="Era" class="w-30">
          <UInput
            :model-value="era.name"
            :model-modifiers="{ lazy: true }"
            @update:model-value="updateEra(index, { name: `${$event}` })"
          />
        </UFormField>
        <UFormField label="Starts in Year" class="w-30">
          <UInput
            type="number"
            :model-value="era.year"
            :model-modifiers="{ lazy: true }"
            @update:model-value="updateEra(index, { year: Number($event) })"
          />
        </UFormField>
        <UButton
          icon="i-lucide-x"
          color="error"
          variant="ghost"
          square
          aria-label="Remove this era"
          @click="updateEras(eras.toSpliced(index, 1))"
        />
      </div>
      <div class="flex items-end gap-2.5">
        <UFormField label="Era" class="w-30">
          <UInput v-model="newEra.name" placeholder="AD" />
        </UFormField>
        <UFormField label="Starts in Year" class="w-30">
          <UInput v-model.number="newEra.year" type="number" />
        </UFormField>
        <UButton
          label="Add era"
          icon="i-lucide-plus"
          :disabled="!newEra.name.trim()"
          @click="addEra"
        />
      </div>
      <div class="grid grid-cols-3 gap-2">
        <UInput
          v-for="(month, index) in months"
          :key="index"
          :model-value="month"
          :model-modifiers="{ lazy: true }"
          :placeholder="`Month ${index + 1}`"
          @update:model-value="updateMonth(index, `${$event}`)"
        />
      </div>
    </section>
  </div>
</template>
