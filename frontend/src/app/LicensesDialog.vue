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
</script>

<template>
  <UModal
    description="PMT's notice and license, and those of the packages it is made with."
    title="Licenses"
    :ui="{ content: 'sm:max-w-3xl', body: 'p-0 sm:p-0' }"
  >
    <template #body>
      <ArticleView class="h-[70vh]">
        <h2>Paradox Modding Tools</h2>
        <pre>{{ NOTICE }}</pre>
        <pre>{{ LICENSE }}</pre>

        <h2>Third-party packages</h2>
        <pre v-if="THIRD_PARTY_NOTICES">{{ THIRD_PARTY_NOTICES }}</pre>
        <p v-else>
          A release build lists the third-party packages here. This build was made without them.
        </p>
      </ArticleView>
    </template>
  </UModal>
</template>
