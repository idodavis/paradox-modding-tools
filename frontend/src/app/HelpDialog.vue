<script setup lang="ts">
import { computed } from "vue";
import { useRoute } from "vue-router";

import { FRAME_HELP, HELP_WORDS } from "@/app/help";
import { findPage } from "@/app/pages";
import { useFrame } from "@/app/useFrame";
import ArticleView from "@/components/ArticleView.vue";
import StepNumber from "@/components/StepNumber.vue";

const route = useRoute();
const frame = useFrame();
const page = computed(() => findPage(route.name));
const sections = computed(() => [...(page.value?.help ?? []), ...FRAME_HELP]);
</script>

<template>
  <UModal
    :title="page ? `Help: ${page.title}` : 'Help'"
    :ui="{ content: 'sm:max-w-3xl', body: 'p-0 sm:p-0', footer: 'justify-between' }"
  >
    <template #body>
      <ArticleView class="h-[65vh]">
        <template v-if="page?.steps.length">
          <h3>Start here</h3>
          <ol class="flex list-none flex-col gap-2 pl-0">
            <li v-for="(step, position) in page.steps" :key="step" class="flex items-start gap-2.5">
              <StepNumber :step="position + 1" />
              {{ step }}
            </li>
          </ol>
          <hr />
        </template>

        <h4>Words PMT uses</h4>
        <p class="flex flex-wrap gap-1.5">
          <UBadge
            v-for="helpWord in HELP_WORDS"
            :key="helpWord.word"
            :label="helpWord.word"
            :title="helpWord.meaning"
          />
        </p>
        <p class="text-12 text-dimmed">Point at a word for what it means.</p>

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
