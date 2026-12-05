<script setup lang="ts">
/**
 * TemplateTab is "Modelo": it says the template changes the store's words and
 * that the look of the page is the style in "Identidade e cores", then lists
 * one row per niche template with its words ("{Peças} · {Serve em} ·
 * {Montagem}"), the one in use marked "Em uso", and "Usar este modelo" on the
 * others, which asks first. After a change the template may suggest another
 * status list, which only Configurações can set.
 */
import type { Template } from '@encomendo/api'
import { BaseButton, IconCheck } from '@encomendo/ui'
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
      O modelo muda as palavras da loja, como Peças, Produtos ou Módulos. A aparência da página é o estilo, em Identidade e cores.
    </p>
    <ul class="rows">
      <li
        v-for="template in templates"
        :key="template.key"
        class="row"
      >
        <div class="row__text">
          <h3>{{ template.name }}</h3>
          <p class="muted">
            {{ wordsOf(template) }}
          </p>
        </div>
        <span
          v-if="template.key === currentKey"
          class="in-use"
        >
          <IconCheck
            :size="14"
            aria-hidden="true"
          />
          Em uso
        </span>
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
h3 {
  margin: 0;
}
/* An h3: the sheet's own title is the h2 above this list. */
h3 {
  font-size: inherit;
  font-weight: 600;
}
.hint,
.muted {
  color: var(--enc-ink-secondary);
}
.rows {
  margin: 0;
  padding: 0;
  list-style: none;
}
/* Rows divided by hairlines, not cards: the list sits inside a sheet, and a sheet never holds another. */
.row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px 12px;
  padding: 12px 0;
  border-top: 1px solid var(--enc-hairline);
}
.row__text {
  min-width: 0;
}
.in-use {
  display: inline-flex;
  align-items: center;
  gap: 4px;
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
  .row {
    flex-direction: column;
    align-items: stretch;
  }
  .in-use {
    align-self: flex-start;
  }
  .link-button {
    justify-content: center;
    width: 100%;
  }
}
</style>
