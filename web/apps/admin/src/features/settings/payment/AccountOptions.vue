<script setup lang="ts">
/**
 * AccountOptions are the settings of an approved account, each saved at once:
 * "Juros do parcelamento" (who pays the card installment cost) and
 * "Antecipação automática do cartão" with its cost note, the worked examples
 * and "Taxa de antecipação" (who pays the anticipation, ADR 0048). When the
 * account's own card rates can't be read, a note says the installments use
 * Asaas's standard table. When Asaas doesn't answer for anticipation, the
 * switch gives way to "Antecipação automática: indisponível no momento." The
 * words come from the design document; the rates and every amount are the
 * API's, never worked out here.
 */
import type { AnticipationEstimate, AnticipationPayer, InstallmentCost, PaymentAccount } from '@encomendo/api'
import { IconAlertTriangle } from '@encomendo/ui'
import { computed, useId } from 'vue'

import { formatMoney, formatRate } from '../../../format'

const props = defineProps<{
  account: PaymentAccount
  busy: boolean
}>()

const emit = defineEmits<{
  installmentCost: [cost: InstallmentCost]
  anticipation: [enabled: boolean]
  anticipationPayer: [payer: AnticipationPayer]
}>()

const costName = useId()
const costHint = useId()
const anticipationHint = useId()
const payerName = useId()
const payerLabel = useId()
const payerHint = useId()

const payer = computed<AnticipationPayer>(() => props.account.anticipationPayer ?? 'store')

/** estimate is the cost note's data; null while the API has none. */
const estimate = computed<AnticipationEstimate | null>(() => props.account.anticipationEstimate)

/** rates is "Receber antes tem custo…"; the safety table's rates are marked "(estimado)". */
const rates = computed(() => {
  const found = estimate.value
  if (found === null) return ''
  const one = formatRate(found.cardOneMonthlyBasisPoints)
  const installments = formatRate(found.cardInstallmentMonthlyBasisPoints)
  const guess = found.source === 'table' ? ' (estimado)' : ''
  return `Receber antes tem custo. O Asaas cobra por mês antecipado: ${one} ao mês no cartão à vista e ${installments} ao mês no parcelado${guess}.`
})

/** examples is "Exemplo: R$ 1.000,00 à vista: cerca de R$ 20,00. R$ 1.000,00 em 3x: …", every amount the API's. */
const examples = computed(() => {
  const found = estimate.value
  if (found === null || found.examples.length === 0) return ''
  const lines = found.examples.map((example) => {
    const amount = formatMoney(example.amount.cents, example.amount.currency)
    const cost = formatMoney(example.cost.cents, example.cost.currency)
    return `${amount} ${example.installments <= 1 ? 'à vista' : `em ${example.installments}x`}: cerca de ${cost}.`
  })
  return `Exemplo: ${lines.join(' ')}`
})

/** suspect is the warning for a rate Asaas reported above 4,00% ao mês, which the table replaced. */
const suspect = computed(() => {
  const found = estimate.value
  if (found === null || !found.suspect || found.suspectBasisPoints === undefined) return ''
  return `O Asaas informou ${formatRate(found.suspectBasisPoints)} ao mês para a antecipação, acima do esperado. Até conferirmos, o Encomendo usa a tabela padrão (estimado). Confira a taxa no app do Asaas ou fale com o suporte do Encomendo.`
})

/**
 * keepSaved puts a radio group back on the saved value before the choice is
 * emitted: the group moves only when the saved account says so, so a refused
 * save leaves the old choice and a second click on the same radio still fires.
 */
function keepSaved(event: Event, saved: string | undefined): void {
  const box = event.target
  if (!(box instanceof HTMLInputElement)) return
  const group = box.closest('fieldset, [role=radiogroup]')
  for (const radio of Array.from(group?.querySelectorAll<HTMLInputElement>('input[type=radio]') ?? [])) radio.checked = radio.value === saved
}

function toggled(event: Event): void {
  const box = event.target
  if (!(box instanceof HTMLInputElement)) return
  const next = box.checked
  // The box moves only when the saved account says so; a refused change leaves it as it was.
  box.checked = props.account.anticipation
  emit('anticipation', next)
}
</script>

<template>
  <div class="options">
    <fieldset>
      <legend>Juros do parcelamento</legend>
      <label class="enc-check">
        <input
          type="radio"
          :name="costName"
          value="store"
          :checked="account.installmentCost === 'store'"
          :disabled="busy"
          :aria-describedby="costHint"
          @change="keepSaved($event, account.installmentCost); emit('installmentCost', 'store')"
        >
        A loja paga (parcelado sem juros)
      </label>
      <label class="enc-check">
        <input
          type="radio"
          :name="costName"
          value="client"
          :checked="account.installmentCost === 'client'"
          :disabled="busy"
          :aria-describedby="costHint"
          @change="keepSaved($event, account.installmentCost); emit('installmentCost', 'client')"
        >
        O cliente paga (o valor da parcela aumenta)
      </label>
      <p
        :id="costHint"
        class="hint"
      >
        Vale para o cartão em até 12x. Pix não tem acréscimo. O cartão à vista só tem acréscimo quando o cliente paga a antecipação.
      </p>
      <p
        v-if="!account.ownRates"
        class="hint"
      >
        As parcelas usam as tarifas padrão do Asaas. Se a loja negociou outra tarifa, ela não aparece aqui.
      </p>
    </fieldset>

    <fieldset>
      <legend>Antecipação automática do cartão</legend>
      <p
        v-if="!account.anticipationAvailable"
        class="hint"
      >
        Antecipação automática: indisponível no momento.
      </p>
      <label
        v-else
        class="enc-check"
      >
        <input
          type="checkbox"
          role="switch"
          :checked="account.anticipation"
          :aria-disabled="busy"
          :disabled="busy"
          :aria-describedby="anticipationHint"
          @change="toggled"
        >
        Antecipar o cartão automaticamente
      </label>
      <p
        :id="anticipationHint"
        class="hint"
      >
        Desligada: o cartão à vista cai em 32 dias e o parcelado, uma parcela por mês. Ligada: o Asaas adianta o dinheiro do cartão.
      </p>
      <div
        v-if="estimate !== null"
        class="cost"
      >
        <p>{{ rates }}</p>
        <p v-if="examples">
          {{ examples }}
        </p>
        <p class="hint">
          O Asaas conta os dias até cada parcela cair, então o valor real pode ser um pouco diferente.
        </p>
        <p
          v-if="suspect"
          role="status"
          class="suspect"
        >
          <IconAlertTriangle
            :size="18"
            aria-hidden="true"
          />
          <span>{{ suspect }}</span>
        </p>
      </div>
      <div
        v-if="account.anticipationAvailable"
        class="payer"
        role="radiogroup"
        :aria-labelledby="payerLabel"
      >
        <span
          :id="payerLabel"
          class="payer-title"
        >Taxa de antecipação</span>
        <label class="enc-check">
          <input
            type="radio"
            :name="payerName"
            value="store"
            :checked="payer === 'store'"
            :disabled="busy || !account.anticipation"
            :aria-describedby="payerHint"
            @change="keepSaved($event, payer); emit('anticipationPayer', 'store')"
          >
          A loja paga
        </label>
        <label class="enc-check">
          <input
            type="radio"
            :name="payerName"
            value="client"
            :checked="payer === 'client'"
            :disabled="busy || !account.anticipation"
            :aria-describedby="payerHint"
            @change="keepSaved($event, payer); emit('anticipationPayer', 'client')"
          >
          O cliente paga (entra no Acréscimo do cartão)
        </label>
        <p
          :id="payerHint"
          class="hint"
        >
          <template v-if="!account.anticipation">
            Ligue a antecipação para escolher.
          </template>
          <template v-else>
            Vale só para o cartão. Quando o cliente paga, a antecipação entra no Acréscimo do cartão, numa linha só, também no cartão à vista. Diferenças de arredondamento ou de taxa ficam com a loja.
          </template>
        </p>
      </div>
    </fieldset>
  </div>
</template>

<style scoped>
/* The two groups are sheets of the section's grid, so the wrapper adds no box. */
.options {
  display: contents;
}
fieldset {
  display: flex;
  flex-direction: column;
  gap: var(--enc-space-2);
  min-width: 0;
  margin: 0;
  padding: 19px 21px;
  /* A ring and no border, so the legend sits inside the sheet as its title (a border would cut through it). */
  border: 0;
  border-radius: var(--enc-radius-card);
  background: var(--enc-surface);
  box-shadow: 0 0 0 1px var(--enc-hairline);
}
/* Floated, the legend is an ordinary line of the sheet, so the sheet's top edge is not drawn through it. */
legend {
  float: left;
  width: 100%;
  margin-bottom: var(--enc-space-3);
  padding: 0;
  font-size: var(--enc-text-section, 19px);
  font-weight: 600;
  line-height: 1.25;
  letter-spacing: -0.012em;
}
legend + * {
  clear: both;
}
.hint {
  margin: 0;
  color: var(--enc-ink-secondary);
}
.cost,
.payer {
  display: flex;
  flex-direction: column;
  gap: var(--enc-space-2);
}
.cost p {
  margin: 0;
}
.payer-title {
  font-weight: 600;
}
.suspect {
  display: flex;
  align-items: flex-start;
  gap: var(--enc-space-2);
  margin: 0;
  color: var(--enc-status-alert-text);
  font-weight: 600;
}

@media (max-width: 640px) {
  fieldset {
    padding: 13px 14px;
  }
}
</style>
