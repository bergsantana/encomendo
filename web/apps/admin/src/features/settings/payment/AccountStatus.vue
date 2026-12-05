<script setup lang="ts">
/**
 * AccountStatus is "Conta no Asaas" with its state in icon and word, the
 * sentence for it, and "Atualizar situação". "Envie os documentos" adds "Abrir
 * o Asaas" (Asaas's login, in a new tab, since documents go to Asaas and never
 * to Encomendo). The state is the API's; nothing is decided here.
 */
import type { PaymentAccount } from '@encomendo/api'
import { BaseButton, PageSection } from '@encomendo/ui'
import { computed } from 'vue'

import PaymentTag from '../../../components/PaymentTag.vue'
import { accountStateView } from './accountState'

const props = defineProps<{
  account: PaymentAccount
  busy: boolean
}>()

const emit = defineEmits<{ refresh: [] }>()

const view = computed(() => (props.account.state === undefined ? null : accountStateView(props.account.state)))

const sentence = computed(() => {
  switch (props.account.state) {
    case 'awaiting_documents':
      return 'O Asaas enviou um e-mail para o endereço informado, com o acesso à conta. Crie a senha e envie os documentos da loja pelo app ou site do Asaas.'
    case 'under_review':
      return 'O Asaas está analisando a conta. Avisamos aqui quando terminar.'
    case 'approved':
      return 'A loja recebe pagamentos online.'
    case 'rejected':
      return props.account.reason ? `O Asaas recusou a conta: ${props.account.reason}. Fale com o suporte do Encomendo.` : 'O Asaas recusou a conta. Fale com o suporte do Encomendo.'
    default:
      return ''
  }
})
</script>

<template>
  <PageSection
    surface
    :level="3"
    title="Conta no Asaas"
  >
    <div class="status">
      <PaymentTag
        v-if="view"
        :label="view.label"
        :icon="view.icon"
        :tone="view.tone"
      />
      <p>{{ sentence }}</p>
      <div class="buttons">
        <a
          v-if="account.state === 'awaiting_documents'"
          class="link-button"
          href="https://www.asaas.com/login"
          target="_blank"
          rel="noopener"
        >Abrir o Asaas</a>
        <BaseButton
          :disabled="busy"
          @click="emit('refresh')"
        >
          Atualizar situação
        </BaseButton>
      </div>
      <template v-if="!account.approved">
        <p>Até a conta ser aprovada, a página da loja fica no ar, mas não recebe pedidos.</p>
        <p class="muted">
          Pix e cartão aparecem na página da loja quando a conta for aprovada. Só então a página recebe pedidos.
        </p>
      </template>
    </div>
  </PageSection>
</template>

<style scoped>
.status {
  display: flex;
  flex-direction: column;
  align-items: flex-start;
  gap: var(--enc-space-2);
}
p {
  margin: 0;
}
.muted {
  color: var(--enc-ink-secondary);
}
.buttons {
  display: flex;
  flex-wrap: wrap;
  gap: var(--enc-space-2);
}
.link-button {
  display: inline-flex;
  align-items: center;
  height: var(--enc-control-height, 32px);
  padding: 0 14px;
  border: 1px solid var(--enc-secondary-border);
  border-radius: var(--enc-radius-card);
  background: var(--enc-surface);
  color: var(--enc-ink);
  font-weight: 600;
  text-decoration: none;
}

@media (max-width: 640px) {
  .buttons {
    flex-direction: column;
    align-self: stretch;
  }
  .link-button {
    justify-content: center;
  }
}
</style>
