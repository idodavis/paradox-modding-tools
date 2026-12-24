<script setup lang="ts">
import ArticleView from "@/components/ArticleView.vue";
import LICENSE from "@repo/LICENSE?raw";
import NOTICE from "@repo/NOTICE?raw";

// A release build writes the notices of the packages PMT is made with beside the frontend's
// sources. Any other build has no such file, and the list it gives is empty.
const [THIRD_PARTY_NOTICES] = Object.values(
  import.meta.glob<string>("@repo/frontend/THIRD_PARTY_NOTICES.txt", {
    query: "?raw",
    import: "default",
    eager: true,
  }),
);
const LICENSE_TEXTS = [NOTICE, LICENSE, THIRD_PARTY_NOTICES].filter(Boolean);
</script>

<template>
  <UModal
    description="PMT's own license, then the packages it is made with, each used under the license shown."
    title="Licenses"
    :ui="{ content: 'sm:max-w-247', body: 'p-0 sm:p-0' }"
  >
    <template #body>
      <ArticleView class="h-[70vh]">
        <p
          v-for="(text, position) in LICENSE_TEXTS"
          :key="position"
          class="font-mono text-12 whitespace-pre-wrap"
        >
          {{ text }}
        </p>
        <p v-if="!THIRD_PARTY_NOTICES">
          A release build lists the third-party packages here. This build was made without them.
        </p>
      </ArticleView>
    </template>
  </UModal>
</template>
