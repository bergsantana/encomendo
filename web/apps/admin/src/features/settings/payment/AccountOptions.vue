<script setup lang="ts">
/**
 * AccountOptions are the two settings of an approved account, each saved at
 * once: "Juros do parcelamento" (who pays the card installment cost) and
 * "Antecipação automática do cartão". When the account's own card rates can't
 * be read, a note says the installments use Asaas's standard table. When
 * Asaas doesn't answer for anticipation, the switch gives way to "Antecipação
 * automática: indisponível no momento." The words come from the design
 * document; the rates and the cost are the API's.
 */
import type { InstallmentCost, PaymentAccount } from '@encomendo/api'
import { computed, useId } from 'vue'

import { formatMonthlyRate } from '../../../format'

const props = defineProps<{
  account: PaymentAccount
  busy: boolean
}>()

const emit = defineEmits<{
  installmentCost: [cost: InstallmentCost]
  anticipation: [enabled: boolean]
}>()

const costName = useId()
const costHint = useId()
const anticipationHint = useId()

/**
 * cost is "{custo}" of the anticipation sentence: the one monthly rate when the
 * card in 1x and in installments cost the same, both when they differ ("2,49%
 * ao mês à vista e 2,99% ao mês parcelado"), and null when Asaas didn't say.
 */
const cost = computed(() => {
  const found = props.account.anticipationCost
  if (found === null) return null
  const one = formatMonthlyRate(found.cardOneMonthlyBasisPoints)
  if (found.cardOneMonthlyBasisPoints === found.cardInstallmentMonthlyBasisPoints) return one
  return `${one} à vista e ${formatMonthlyRate(found.cardInstallmentMonthlyBasisPoints)} parcelado`
})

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
          @change="emit('installmentCost', 'store')"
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
          @change="emit('installmentCost', 'client')"
        >
        O cliente paga (o valor da parcela aumenta)
      </label>
      <p
        :id="costHint"
        class="hint"
      >
        Vale para o cartão em até 12x. Pix e cartão à vista não têm acréscimo.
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
        Desligada: o cartão à vista cai em 32 dias e o parcelado, uma parcela por mês. Ligada: o Asaas adianta o dinheiro do cartão, com o custo informado pelo Asaas{{ cost === null ? '' : `: ${cost}` }}.
      </p>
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

@media (max-width: 640px) {
  fieldset {
    padding: 13px 14px;
  }
}
</style>
