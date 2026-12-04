<script setup lang="ts">
/**
 * PrivacyView is `/privacidade`: Encomendo's approved privacy notice for the
 * store (ADR 0043, `docs/product/privacy-notice.md`), word for word, with the
 * store's name, CNPJ, WhatsApp, e-mail, the text's date and the retention filled
 * in from `getStorePrivacy`. The text is Encomendo's, never the store's. Meta
 * asks every lead form for this link, so it opens while the store page is off
 * the air, and it is the one store screen with no cart, no sign-in, no measuring
 * and no cookie. The store's name or logo and colours come from the frame around
 * it; "Voltar para a loja" shows only when the page is published. The store page
 * does not link here yet (phase 4).
 */
import { computed, onBeforeUnmount, onMounted, watch } from 'vue'
import { RouterLink } from 'vue-router'

import { usePageStore } from '../../../stores/page'
import { buildNotice, type Span } from '../notice'
import { usePrivacyStore } from '../store'

const privacy = usePrivacyStore()
const page = usePageStore()

onMounted(() => privacy.load())

const blocks = computed(() => (privacy.data === null ? [] : buildNotice(privacy.data)))
const published = computed(() => page.page?.published === true)

// The tab names the notice and the store; the store's own name wins over the page title App sets.
watch(
  () => [page.page?.name, privacy.data?.storeName],
  ([pageName, noticeName]) => {
    const name = pageName ?? noticeName
    if (name !== undefined) document.title = `Aviso de privacidade — ${name}`
  },
  { immediate: true },
)

// Leaving the notice gives the tab back to the store page, whose own title is only set when the name changes.
onBeforeUnmount(() => {
  if (page.page?.name !== undefined) document.title = page.page.name
})

/** key makes a stable key for a span: its text and place are enough, a notice never reorders. */
function spanKey(span: Span, index: number): string {
  return `${index}-${span.text}`
}
</script>

<template>
  <article class="privacy">
    <p
      v-if="privacy.status === 'idle' || privacy.status === 'loading'"
      role="status"
    >
      Carregando…
    </p>

    <section
      v-else-if="privacy.status === 'not_found'"
      class="privacy__missing"
    >
      <h1>Loja não encontrada.</h1>
    </section>

    <section
      v-else-if="privacy.status === 'failed'"
      class="privacy__missing"
    >
      <p role="alert">
        {{ privacy.error }}
      </p>
      <button
        type="button"
        class="privacy__button"
        @click="privacy.load()"
      >
        Tentar de novo
      </button>
    </section>

    <template v-else>
      <RouterLink
        v-if="published"
        class="privacy__back"
        :to="{ name: 'home' }"
      >
        Voltar para a loja
      </RouterLink>
      <template
        v-for="(block, index) in blocks"
        :key="index"
      >
        <h2 v-if="block.kind === 'title'">
          <template
            v-for="(span, at) in block.spans"
            :key="spanKey(span, at)"
          >
            {{ span.text }}
          </template>
        </h2>
        <h3 v-else-if="block.kind === 'heading'">
          <template
            v-for="(span, at) in block.spans"
            :key="spanKey(span, at)"
          >
            {{ span.text }}
          </template>
        </h3>
        <p v-else-if="block.kind === 'text'">
          <template
            v-for="(span, at) in block.spans"
            :key="spanKey(span, at)"
          >
            <a
              v-if="span.href"
              :href="span.href"
              target="_blank"
              rel="noopener noreferrer"
            >{{ span.text }}</a>
            <strong v-else-if="span.strong">{{ span.text }}</strong>
            <template v-else>
              {{ span.text }}
            </template>
          </template>
        </p>
        <ul v-else>
          <li
            v-for="(item, at) in block.items"
            :key="at"
          >
            <template
              v-for="(span, inner) in item"
              :key="spanKey(span, inner)"
            >
              <a
                v-if="span.href"
                :href="span.href"
                :target="span.href.startsWith('mailto:') ? undefined : '_blank'"
                rel="noopener noreferrer"
              >{{ span.text }}</a>
              <strong v-else-if="span.strong">{{ span.text }}</strong>
              <template v-else>
                {{ span.text }}
              </template>
            </template>
          </li>
        </ul>
      </template>
    </template>
  </article>
</template>

<style scoped>
.privacy {
  display: flex;
  flex-direction: column;
  gap: 12px;
  color: var(--enc-ink);
  font-size: 1.0625rem;
  line-height: 1.55;
  overflow-wrap: anywhere;
}
.privacy h1,
.privacy h2,
.privacy h3,
.privacy p,
.privacy ul {
  margin: 0;
}
.privacy h2 {
  font-size: 1.375rem;
  line-height: 1.25;
}
.privacy h3 {
  margin-top: 12px;
  font-size: 1.125rem;
}
.privacy ul {
  display: flex;
  flex-direction: column;
  gap: 6px;
  padding-left: 22px;
}
.privacy a {
  color: var(--enc-ink);
}
/* A link or button is a thumb target at least as tall as the store's controls. */
.privacy__back,
.privacy__button {
  display: inline-flex;
  align-items: center;
  align-self: flex-start;
  min-height: var(--enc-control-height, 48px);
  font-weight: 600;
}
.privacy__button {
  padding: 0 16px;
  border: 1px solid var(--enc-secondary-border);
  border-radius: var(--enc-radius-card);
  background: var(--enc-surface);
  color: var(--enc-ink);
  font: inherit;
  font-weight: 600;
}
.privacy__missing {
  display: grid;
  gap: 12px;
  justify-items: start;
}
</style>
