<script setup lang="ts">
/**
 * CatalogTab is "Catálogo": the switches "Kits prontos", "Monte o seu" and
 * "Acompanhar pedido", each with its hint, "Filtro da página" (the field of
 * the store's items the client chooses first, "Serve em") and "Exibição de
 * preços" (ADR 0037). At least one of the first two stays on. The niche words
 * in the hints are the store's. The installment choices ("Parcelamento no
 * cartão", "Mostrar parcelas", "Mostrar total parcelado") work only once the
 * store's Asaas account is approved (`onlinePaymentApproved`); until then they
 * are shown disabled with the reason. The installments themselves are the
 * server's: the page never works one out.
 */
import type { Attribute, CatalogDisplay, StoreWords } from '@encomendo/api'
import { BaseButton, BaseSelect, PageSection } from '@encomendo/ui'
import { computed, useId } from 'vue'

import type { Issues, SectionsDraft } from '../form'

const props = defineProps<{
  attributes: readonly Attribute[]
  words: StoreWords
  issues: Issues
  busy: boolean
  /** onlinePaymentApproved is the store's Asaas account being approved, which is what makes installments exist. */
  onlinePaymentApproved?: boolean
}>()

const model = defineModel<SectionsDraft>({ required: true })
const display = defineModel<CatalogDisplay>('display', { required: true })

const emit = defineEmits<{
  save: []
}>()

const prefix = useId()
// Not in the design document: it words why the choices are off before the account is approved.
const installmentsWhy = 'O parcelamento no cartão vale quando a conta do Asaas da loja for aprovada, em Configurações › Pagamento.'
const installmentsHint = 'O parcelamento vem do Asaas e aparece nos produtos que podem ser divididos em duas ou mais parcelas. O total parcelado só aparece quando o servidor o informa.'

const filterOptions = computed(() => [{ value: '', label: 'Nenhum' }, ...props.attributes.map((attribute) => ({ value: attribute.id, label: attribute.name }))])
const filterName = computed(() => props.attributes.find((attribute) => attribute.id === model.value.filterAttributeId)?.name)

const switches = computed<{ key: 'kits' | 'build' | 'tracking'; label: string; hint: string }[]>(() => [
  { key: 'kits', label: 'Kits prontos', hint: 'Kits montados por você, com preço fechado.' },
  { key: 'build', label: 'Monte o seu', hint: `O cliente escolhe ${props.words.item} por ${props.words.item}.` },
  { key: 'tracking', label: 'Acompanhar pedido', hint: 'Campo para o cliente abrir o pedido pelo link.' },
])

function toggle(key: 'kits' | 'build' | 'tracking', event: Event): void {
  if (!(event.target instanceof HTMLInputElement)) return
  model.value = { ...model.value, [key]: event.target.checked }
}

function pick(value: string): void {
  model.value = { ...model.value, filterAttributeId: value }
}

function show(key: 'showCash' | 'showInstallments' | 'showInstallmentTotal', event: Event): void {
  if (event.target instanceof HTMLInputElement) display.value = { ...display.value, [key]: event.target.checked }
}
</script>

<template>
  <form
    class="tab"
    aria-label="Catálogo"
    novalidate
    @submit.prevent="emit('save')"
  >
    <PageSection title="Seções">
      <div class="group">
        <div
          v-for="entry in switches"
          :key="entry.key"
          class="switch"
        >
          <label class="enc-check">
            <input
              type="checkbox"
              :checked="model[entry.key]"
              :aria-describedby="`${prefix}-${entry.key}`"
              @change="toggle(entry.key, $event)"
            >
            {{ entry.label }}
          </label>
          <p
            :id="`${prefix}-${entry.key}`"
            class="hint"
          >
            {{ entry.hint }}
          </p>
        </div>
        <p
          v-if="issues.sections"
          role="alert"
          class="error"
        >
          {{ issues.sections }}
        </p>

        <BaseSelect
          :model-value="model.filterAttributeId"
          label="Filtro da página"
          :options="filterOptions"
          :error="issues.filterAttributeId ?? null"
          @update:model-value="pick"
        />
        <p
          v-if="filterName"
          class="hint"
        >
          O cliente escolhe primeiro: {{ filterName }}.
        </p>
      </div>
    </PageSection>

    <PageSection title="Exibição de preços">
      <div class="group">
        <fieldset>
          <legend>Destaque</legend>
          <label class="enc-check">
            <input
              type="radio"
              :name="`${prefix}-priority`"
              value="cash"
              :checked="display.priority === 'cash'"
              @change="display = { ...display, priority: 'cash' }"
            >
            Pagamento à vista / Pix
          </label>
          <label class="enc-check">
            <input
              type="radio"
              :name="`${prefix}-priority`"
              value="installments"
              :disabled="!onlinePaymentApproved"
              :checked="display.priority === 'installments'"
              :aria-describedby="`${prefix}-why`"
              @change="display = { ...display, priority: 'installments' }"
            >
            Parcelamento no cartão
          </label>
        </fieldset>
        <label class="enc-check">
          <input
            type="checkbox"
            :checked="display.showCash"
            @change="show('showCash', $event)"
          >
          Mostrar preço à vista / Pix
        </label>
        <label class="enc-check">
          <input
            type="checkbox"
            :disabled="!onlinePaymentApproved"
            :checked="display.showInstallments"
            :aria-describedby="`${prefix}-why`"
            @change="show('showInstallments', $event)"
          >
          Mostrar parcelas
        </label>
        <label class="enc-check">
          <input
            type="checkbox"
            :disabled="!onlinePaymentApproved"
            :checked="display.showInstallmentTotal"
            :aria-describedby="`${prefix}-why`"
            @change="show('showInstallmentTotal', $event)"
          >
          Mostrar total parcelado
        </label>
        <p
          :id="`${prefix}-why`"
          class="hint"
        >
          {{ onlinePaymentApproved ? installmentsHint : installmentsWhy }}
        </p>
        <p class="hint">
          Produtos com Preço sob consulta mostram Consultar produto, em qualquer configuração.
        </p>
        <p
          v-if="!display.showCash"
          class="hint"
        >
          O cartão do produto mostra Preço na revisão do pedido. O carrinho, o resumo e o pedido sempre mostram todos os valores.
        </p>
      </div>
    </PageSection>

    <div class="actions enc-sheet-actions">
      <BaseButton
        type="submit"
        :disabled="busy"
      >
        Salvar
      </BaseButton>
    </div>
  </form>
</template>

<style scoped>
.tab {
  display: flex;
  flex-direction: column;
  gap: var(--enc-space-4);
  min-width: 0;
  max-width: 560px;
}
.group {
  display: flex;
  flex-direction: column;
  gap: var(--enc-space-3);
}
p {
  margin: 0;
}
.hint {
  color: var(--enc-ink-secondary);
}
.switch .hint {
  padding-left: 24px;
}
.error {
  color: var(--enc-status-alert-text);
  font-weight: 600;
}
fieldset {
  display: flex;
  flex-direction: column;
  gap: var(--enc-space-2);
  min-width: 0;
  margin: 0;
  padding: var(--enc-space-3);
  border: 1px solid var(--enc-hairline);
  border-radius: var(--enc-radius-card);
}
legend {
  padding: 0 4px;
  font-weight: 600;
}
.actions {
  display: flex;
  gap: var(--enc-space-2);
}

@media (max-width: 640px) {
  .switch .hint {
    padding-left: 32px;
  }
}
</style>
