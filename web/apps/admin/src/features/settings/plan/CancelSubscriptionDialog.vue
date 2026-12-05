<script setup lang="ts">
/**
 * CancelSubscriptionDialog is "Cancelar a assinatura?" (the Dono, ADR 0049,
 * Q3): it names the day the cancel takes effect, which the backend worked out
 * for this state (`cancelOutcome`): the end of the paid period, the end of the
 * trial, or now when the current period's invoice is unpaid. It always adds
 * what happens to ads and campaigns. "Cancelar assinatura" does it; "Voltar"
 * leaves everything as it was. A sheet on the phone.
 */
import type { Billing } from '@encomendo/api'
import { BaseButton, BaseDialog } from '@encomendo/ui'
import { computed } from 'vue'

import { formatCivilDate } from '../../../format'

const props = defineProps<{
  billing: Billing
  busy: boolean
  /** error is why the cancel was refused. */
  error: string | null
}>()

const emit = defineEmits<{
  confirm: []
  close: []
}>()

const outcome = computed(() => props.billing.cancelOutcome)
const day = computed(() => (outcome.value === undefined ? '' : formatCivilDate(outcome.value.effectiveOn)))
const trial = computed(() => props.billing.state === 'trialing')
</script>

<template>
  <BaseDialog
    title="Cancelar a assinatura?"
    @close="emit('close')"
  >
    <div class="cancel">
      <p v-if="outcome?.atOnce">
        Como a fatura deste período não foi paga, o cancelamento vale agora: a loja fica suspensa na hora, e a fatura é cancelada. Os dados ficam guardados.
      </p>
      <p v-else-if="trial">
        O teste continua até {{ day }}. Depois disso, a loja fica suspensa, sem nenhuma cobrança. Os dados ficam guardados.
      </p>
      <p v-else>
        A loja continua funcionando até {{ day }}, o fim do período já pago. Depois disso, a loja fica suspensa: a equipe não entra, e a página da loja fica no ar sem receber pedidos. Os dados ficam guardados. O período já pago não é devolvido.
      </p>
      <p>Os anúncios no ar são pausados e as campanhas agendadas, canceladas. Para voltar, escolha um plano e pague a fatura.</p>
      <p
        v-if="error"
        role="alert"
        class="error"
      >
        {{ error }}
      </p>
      <div class="buttons enc-sheet-actions">
        <BaseButton
          variant="primary"
          :disabled="busy"
          @click="emit('confirm')"
        >
          Cancelar assinatura
        </BaseButton>
        <BaseButton @click="emit('close')">
          Voltar
        </BaseButton>
      </div>
    </div>
  </BaseDialog>
</template>

<style scoped>
.cancel {
  display: flex;
  flex-direction: column;
  gap: var(--enc-space-3);
}
p {
  margin: 0;
}
.error {
  color: var(--enc-status-alert-text);
  font-weight: 600;
}
.buttons {
  display: flex;
  flex-wrap: wrap;
  gap: var(--enc-space-2);
}
</style>
