<script setup lang="ts">
/**
 * RulesEditor is "Tabela de frete" in Configurações › Envio: the store's own
 * rules (its own delivery, or fixed prices by region), shown beside the
 * carriers' options or alone while Melhor Envio is not connected. It holds the
 * rows and hands them to the store on "Salvar tabela", which replaces the
 * whole table in order. Which rule wins for a CEP is the server's: the note
 * under the list only explains it.
 */
import type { ShippingSettings } from '@encomendo/api'
import { BaseButton, IconPlus, PageSection } from '@encomendo/ui'
import { ref } from 'vue'

import { maxRules, moveRule, newRule, type RuleDraft, rulesFromSettings } from './rulesForm'
import RuleFields from './RuleFields.vue'

const props = defineProps<{
  settings: ShippingSettings
  saving: boolean
  notice: string | null
  error: string | null
  /** fieldErrors are keyed the way the API names them, `rules[0].label`. */
  fieldErrors: Readonly<Record<string, string>>
  conflict: boolean
}>()

const emit = defineEmits<{
  save: [rules: RuleDraft[]]
  reload: []
}>()

const rows = ref<RuleDraft[]>(rulesFromSettings(props.settings.rules))

function setRow(index: number, value: RuleDraft): void {
  rows.value = rows.value.map((row, at) => (at === index ? value : row))
}

function remove(index: number): void {
  rows.value = rows.value.filter((_, at) => at !== index)
}
</script>

<template>
  <form
    class="table"
    novalidate
    @submit.prevent="emit('save', rows)"
  >
    <PageSection
      surface
      :level="3"
      title="Tabela de frete"
    >
      <p class="muted">
        Para a entrega da própria loja ou preços fixos por região. Aparece junto com as transportadoras, ou sozinha quando o Melhor Envio não está conectado.
      </p>

      <p
        v-if="notice"
        role="status"
        class="strong"
      >
        {{ notice }}
      </p>
      <div
        v-if="error"
        class="alert"
        role="alert"
      >
        <p>{{ error }}</p>
        <BaseButton
          v-if="conflict"
          @click="emit('reload')"
        >
          Recarregar
        </BaseButton>
      </div>
      <p
        v-if="fieldErrors.rules"
        class="alert"
        role="alert"
      >
        {{ fieldErrors.rules }}
      </p>

      <p
        v-if="rows.length === 0"
        class="muted"
      >
        Nenhuma regra ainda. Sem regras e sem o Melhor Envio, o cliente vê Frete a combinar com a loja.
      </p>

      <RuleFields
        v-for="(row, index) in rows"
        :key="row.key"
        :model-value="row"
        :index="index"
        :count="rows.length"
        :errors="fieldErrors"
        @update:model-value="setRow(index, $event)"
        @up="rows = moveRule(rows, index, -1)"
        @down="rows = moveRule(rows, index, 1)"
        @remove="remove(index)"
      />

      <div>
        <BaseButton
          :disabled="rows.length >= maxRules"
          @click="rows = [...rows, newRule()]"
        >
          <IconPlus
            :size="16"
            aria-hidden="true"
          />
          Adicionar regra
        </BaseButton>
      </div>

      <p class="muted">
        Quando várias regras servem para um CEP, valem as mais específicas: faixa de CEP antes de estado, estado antes de Todo o Brasil. Regras do mesmo nível aparecem todas como opções.
      </p>

      <div class="buttons">
        <BaseButton
          variant="primary"
          type="submit"
          :disabled="saving"
        >
          Salvar tabela
        </BaseButton>
      </div>
    </PageSection>
  </form>
</template>

<style scoped>
p {
  margin: 0;
}
.muted {
  color: var(--enc-ink-secondary);
}
.strong {
  font-weight: 600;
}
.alert {
  display: flex;
  align-items: center;
  gap: var(--enc-space-3);
  font-weight: 600;
  color: var(--enc-status-alert-text);
}
.buttons {
  display: flex;
  gap: var(--enc-space-2);
}

@media (max-width: 640px) {
  .alert {
    flex-wrap: wrap;
  }
  /* The phone's "Salvar tabela" stays in reach above the bottom bar while the cards scroll. */
  .buttons {
    position: sticky;
    bottom: var(--bottom-nav-height, 0px);
    z-index: 1;
    margin: 0 -14px;
    padding: var(--enc-space-3) 14px;
    border-top: 1px solid var(--enc-hairline);
    background: var(--enc-surface);
  }
  .buttons > .enc-button {
    flex: 1 1 auto;
  }
}
</style>
