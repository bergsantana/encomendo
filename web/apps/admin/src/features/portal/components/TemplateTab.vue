<script setup lang="ts">
/**
 * TemplateTab is "Modelo": one card per niche template with its words
 * ("{Peças} · {Serve em} · {Montagem}"), the one in use marked "Em uso", and
 * "Usar este modelo" on the others, which asks first. After a change the
 * template may suggest another status list, which only Configurações can
 * set.
 */
import type { Template } from '@encomendo/api'
import { BaseButton } from '@encomendo/ui'
import { computed, ref } from 'vue'
import { RouterLink } from 'vue-router'

import type { SuggestedWorkflow } from '../form'
import ConfirmDialog from './ConfirmDialog.vue'

const props = defineProps<{
  templates: readonly Template[]
  /** currentKey is the key of the template in use. */
  currentKey: string
  /** styleKey and styleName are the page style saved ("" and "Padrão" for none). */
  styleKey: string
  styleName: string
  busy: boolean
  suggested: SuggestedWorkflow | null
  /** canSettings shows the link to Configurações, which only the owner opens. */
  canSettings: boolean
}>()

const emit = defineEmits<{
  use: [template: Template]
}>()

const asking = ref<Template | null>(null)

function wordsOf(template: Template): string {
  const { items, fits, assembly } = template.words
  return [items, fits, assembly].filter((word) => word !== null).join(' · ')
}

/** question is the confirmation's sentence: the words the store gets, and what is created, never what is deleted. */
const question = computed(() => {
  const template = asking.value
  if (template === null) return ''
  const { items, fits, assembly } = template.words
  const names = fits === null ? `${items} e ${assembly}` : `${items}, ${fits} e ${assembly}`
  const created = fits === null ? 'As categorias que faltam são criadas' : `As categorias e o campo ${fits} que faltam são criados`
  return `As palavras da loja passam a ser ${names}. ${created}; nada é apagado.`
})

/**
 * styleReset is the sentence added when the new Modelo has no such style
 * (docs/product/design-document.md, "Modelo"): the page goes back to Padrão
 * and the server keeps the hero. Padrão belongs to every Modelo, so it never
 * asks.
 */
const styleReset = computed(() => {
  const template = asking.value
  if (template === null || props.styleKey === '') return ''
  if ((template.presentations ?? []).some((style) => style.key === props.styleKey)) return ''
  const owner = props.templates.find((candidate) => candidate.key === props.currentKey)
  return `O estilo ${props.styleName} é só do modelo ${owner?.name ?? props.currentKey}; a página volta ao Padrão.`
})

function confirm(): void {
  if (asking.value === null) return
  emit('use', asking.value)
  asking.value = null
}
</script>

<template>
  <section
    class="tab"
    aria-label="Modelo"
  >
    <p class="hint">
      O modelo dá à loja as palavras do seu tipo de negócio.
    </p>
    <ul class="cards">
      <li
        v-for="template in templates"
        :key="template.key"
        class="card"
      >
        <h2>{{ template.name }}</h2>
        <p class="muted">
          {{ wordsOf(template) }}
        </p>
        <span
          v-if="template.key === currentKey"
          class="in-use"
        >Em uso</span>
        <BaseButton
          v-else
          :disabled="busy"
          :aria-label="`Usar este modelo, ${template.name}`"
          @click="asking = template"
        >
          Usar este modelo
        </BaseButton>
      </li>
    </ul>
    <p
      v-if="suggested"
      class="suggestion"
    >
      Este modelo sugere a lista de status {{ suggested.name }}. Você pode trocar em Configurações.
      <RouterLink
        v-if="canSettings"
        :to="{ name: 'settings' }"
        class="link-button"
      >
        Ir para Configurações
      </RouterLink>
    </p>

    <ConfirmDialog
      v-if="asking"
      :title="`Usar o modelo ${asking.name}?`"
      confirm="Usar modelo"
      :busy="busy"
      @confirm="confirm"
      @close="asking = null"
    >
      {{ question }}
      {{ styleReset }}
    </ConfirmDialog>
  </section>
</template>

<style scoped>
.tab {
  display: flex;
  flex-direction: column;
  gap: 16px;
}
p,
h2 {
  margin: 0;
}
/* An h2 because the page's h1 is the only heading above it; sized as a section title. */
h2 {
  font-size: var(--enc-text-section, 16px);
}
.hint,
.muted {
  color: var(--enc-ink-secondary);
}
.cards {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(220px, 1fr));
  gap: 12px;
  margin: 0;
  padding: 0;
  list-style: none;
}
.card {
  display: flex;
  flex-direction: column;
  align-items: flex-start;
  gap: 8px;
  padding: 12px;
  border: 1px solid var(--enc-hairline);
  border-radius: var(--enc-radius-card);
  background: var(--enc-surface);
}
.in-use {
  padding: 2px 6px;
  border-radius: var(--enc-radius-badge);
  background: var(--enc-status-ready-fill);
  color: var(--enc-status-ready-text);
  font-weight: 600;
}
.suggestion {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 8px 12px;
  font-weight: 600;
}
.link-button {
  display: inline-flex;
  align-items: center;
  min-height: var(--enc-control-height, 32px);
  padding: 0 14px;
  border: 1px solid var(--enc-secondary-border);
  border-radius: var(--enc-radius-card);
  background: var(--enc-surface);
  color: var(--enc-ink);
  font-weight: 600;
  text-decoration: none;
}

@media (max-width: 640px) {
  .cards {
    grid-template-columns: 1fr;
  }
  .card :deep(.enc-button) {
    align-self: stretch;
  }
  .link-button {
    justify-content: center;
    width: 100%;
  }
}
</style>
