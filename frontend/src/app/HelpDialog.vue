<script setup lang="ts">
import { computed } from "vue";
import { useRoute } from "vue-router";

import { FRAME_HELP, HELP_WORDS } from "@/app/help";
import { findPage } from "@/app/pages";
import { useFrame } from "@/app/useFrame";
import ArticleView from "@/components/ArticleView.vue";

const route = useRoute();
const frame = useFrame();
const page = computed(() => findPage(route.name));
const sections = computed(() => [...(page.value?.help ?? []), ...FRAME_HELP]);
</script>

<template>
  <UModal
    description="Where to start on this page, the terms PMT uses, and what each part does."
    :title="page ? `Help: ${page.title}` : 'Help'"
    :ui="{ content: 'sm:max-w-3xl', body: 'p-0 sm:p-0', footer: 'justify-between' }"
  >
    <template #body>
      <ArticleView class="h-[65vh]">
        <template v-if="page?.steps.length">
          <h2>Start here</h2>
          <ol>
            <li v-for="step in page.steps" :key="step">{{ step }}</li>
          </ol>
        </template>

        <h2>Words PMT uses</h2>
        <ul>
          <li v-for="helpWord in HELP_WORDS" :key="helpWord.word">
            <strong>{{ helpWord.word }}</strong>: {{ helpWord.meaning }}
          </li>
        </ul>

        <template v-for="section in sections" :key="section.heading">
          <h2>{{ section.heading }}</h2>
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
