<script setup lang="ts">
/**
 * PageHeader is the top of a screen: its one `<h1>`, a line of context under
 * it (a date, a count) and the screen's actions on the right. Every admin
 * screen starts with it, so titles share one size, one weight and one place;
 * on a phone the actions drop under the title and fill the row. The primary
 * action of the screen goes in the `actions` slot, and there is only one.
 * The `title` slot replaces the plain title text when part of it is a code
 * (set it in `enc-code`, such as "Pedido de compra C-0012"); `title` stays
 * required because it is the page's name for the document and for tests.
 * The `status` slot sits beside the title, outside the `<h1>`, for a badge
 * that says the record's state (admin v2) without joining its name.
 */
defineProps<{
  /** pt-BR screen name; the page's only h1. */
  title: string
}>()
</script>

<template>
  <header class="enc-page-header">
    <div class="enc-page-header__text">
      <div
        v-if="$slots.status"
        class="enc-page-header__title-row"
      >
        <h1 class="enc-page-header__title">
          <slot name="title">
            {{ title }}
          </slot>
        </h1>
        <slot name="status" />
      </div>
      <h1
        v-else
        class="enc-page-header__title"
      >
        <slot name="title">
          {{ title }}
        </slot>
      </h1>
      <div
        v-if="$slots.default"
        class="enc-page-header__meta"
      >
        <slot />
      </div>
    </div>
    <div
      v-if="$slots.actions"
      class="enc-page-header__actions"
    >
      <slot name="actions" />
    </div>
  </header>
</template>

<style scoped>
.enc-page-header {
  display: flex;
  flex-wrap: wrap;
  align-items: flex-start;
  justify-content: space-between;
  gap: var(--enc-space-2) var(--enc-space-4);
  width: 100%;
}
.enc-page-header__text {
  display: flex;
  flex-direction: column;
  gap: var(--enc-space-1);
  min-width: 0;
}
.enc-page-header__title {
  margin: 0;
  font-size: var(--enc-text-page, 32px);
  font-weight: 600;
  line-height: 1.15;
  letter-spacing: -0.025em;
  text-wrap: balance;
}
.enc-page-header__title-row {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 6px 12px;
}
.enc-page-header__meta {
  color: var(--enc-ink-secondary);
}
.enc-page-header__actions {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: var(--enc-space-2);
}

/* Phone: the actions take the row under the title, each growing to share it. */
@media (max-width: 640px) {
  .enc-page-header__actions {
    width: 100%;
  }
  .enc-page-header__actions > :deep(*) {
    flex: 1 1 auto;
  }
}
</style>
