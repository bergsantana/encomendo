<script setup lang="ts">
/**
 * PageSection is one titled block of a screen: a heading (an `<h2>` by
 * default, so the page keeps its order: h1, then h2) with optional actions on
 * its right, and the content under it. Sections separate with the page's own
 * gap; the title sits closer to its content than to the section above.
 */
withDefaults(
  defineProps<{
    /** pt-BR section name. */
    title: string
    /** Heading level: 2 under the page title, 3 inside another section. */
    level?: 2 | 3
  }>(),
  { level: 2 },
)
</script>

<template>
  <section class="enc-section">
    <div class="enc-section__head">
      <component
        :is="`h${level}`"
        class="enc-section__title"
      >
        {{ title }}
      </component>
      <div
        v-if="$slots.actions"
        class="enc-section__actions"
      >
        <slot name="actions" />
      </div>
    </div>
    <slot />
  </section>
</template>

<style scoped>
.enc-section {
  display: flex;
  flex-direction: column;
  gap: var(--enc-space-3);
  min-width: 0;
}
.enc-section__head {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  justify-content: space-between;
  gap: var(--enc-space-2) var(--enc-space-4);
}
.enc-section__title {
  margin: 0;
  font-size: var(--enc-text-section, 16px);
  font-weight: 600;
}
.enc-section__actions {
  display: flex;
  flex-wrap: wrap;
  gap: var(--enc-space-2);
}
</style>
