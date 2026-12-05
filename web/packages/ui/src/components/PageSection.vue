<script setup lang="ts">
/**
 * PageSection is one titled block of a screen: a heading (an `<h2>` by
 * default, so the page keeps its order: h1, then h2) with optional actions on
 * its right, and the content under it. Sections separate with the page's own
 * gap; the title sits closer to its content than to the section above.
 * `surface` puts it on a white sheet with a hairline edge (admin v2), for a
 * block that stands on the ground beside others; never nest one in another.
 */
withDefaults(
  defineProps<{
    /** pt-BR section name. */
    title: string
    /** Heading level: 2 under the page title, 3 inside another section. */
    level?: 2 | 3
    /** surface draws the section as a sheet on the ground. */
    surface?: boolean
  }>(),
  { level: 2, surface: false },
)
</script>

<template>
  <section
    class="enc-section"
    :class="{ 'enc-section--surface': surface }"
  >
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
.enc-section--surface {
  padding: 19px 21px;
  border: 1px solid var(--enc-hairline);
  border-radius: var(--enc-radius-card);
  background: var(--enc-surface);
}
.enc-section__title {
  margin: 0;
  font-size: var(--enc-text-section, 19px);
  font-weight: 600;
  line-height: 1.25;
  letter-spacing: -0.012em;
}
.enc-section__actions {
  display: flex;
  flex-wrap: wrap;
  gap: var(--enc-space-2);
}
/* Phone: a sheet keeps 14 px inside, so the 16 px page padding and it add up to the v2 measure. */
@media (max-width: 640px) {
  .enc-section--surface {
    padding: 13px 14px;
  }
}
</style>
