<script setup lang="ts">
import { computed, useTemplateRef, watch } from "vue";
import { useRoute } from "vue-router";

import { FRAME_HELP, HELP_TERMS } from "@/app/help";
import { findPage } from "@/app/pages";
import { useFrame } from "@/app/useFrame";
import ArticleView from "@/components/ArticleView.vue";
import StepNumber from "@/components/StepNumber.vue";

const { shown = undefined } = defineProps<{
  /** Where Help opens: at the words PMT uses for "terms", else at its top. */
  shown?: "terms";
}>();

const route = useRoute();
const frame = useFrame();
const page = computed(() => findPage(route.name));
const sections = computed(() => [...(page.value?.help ?? []), ...FRAME_HELP]);

// The dialog draws its body a moment after it opens.
const terms = useTemplateRef("terms");
watch(terms, (element) => shown === "terms" && element?.scrollIntoView());
</script>

<template>
  <UModal
    :title="page ? `Help: ${page.title}` : 'Help'"
    :ui="{ content: 'sm:max-w-247', body: 'p-0 sm:p-0', footer: 'justify-between' }"
  >
    <template #body>
      <ArticleView class="h-[65vh]">
        <div v-if="page?.steps.length" class="ps-5">
          <h3>Start here</h3>
          <ol class="flex list-none flex-col gap-2 pl-0">
            <li v-for="(step, position) in page.steps" :key="step" class="flex items-start gap-2.5">
              <StepNumber :step="position + 1" />
              {{ step }}
            </li>
          </ol>
        </div>
        <hr v-if="page?.steps.length" />

        <div ref="terms" class="ps-5">
          <h4 class="text-12 text-toned">Words PMT uses</h4>
          <p class="flex flex-wrap gap-1.5">
            <UTooltip v-for="helpTerm in HELP_TERMS" :key="helpTerm.term" :text="helpTerm.meaning">
              <UBadge class="bg-accented font-normal" :label="helpTerm.term" />
            </UTooltip>
          </p>
          <p class="text-12 text-dimmed">Point at a word for what it means.</p>
        </div>

        <template v-for="section in sections" :key="section.heading">
          <h3>{{ section.heading }}</h3>
          <p>{{ section.text }}</p>
        </template>
      </ArticleView>
    </template>
    <template #footer>
      <p class="text-dimmed">Found a bug? Copy diagnostics and paste them into a GitHub issue.</p>
      <div class="flex gap-2">
        <UButton icon="i-lucide-bug" label="Report a bug" @click="frame.reportBug()" />
        <UButton
          icon="i-lucide-clipboard-list"
          label="Copy diagnostics"
          @click="frame.copyBugReport()"
        />
      </div>
    </template>
  </UModal>
</template>
