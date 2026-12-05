<script setup lang="ts">
/**
 * ConnectionCard is "Melhor Envio" in Configurações › Envio (the Dono,
 * `shipping:connect`): not connected, connected with the account and the
 * balance, or needing to reconnect, always in icon and word. With the
 * server's switch off it only says that the carrier quote is not available.
 * The state, the account and the balance are the API's; the screen only words
 * them. "Desconectar" asks first, because it stops quotes and labels.
 */
import type { ShippingConnection, ShippingConnectionState } from '@encomendo/api'
import { BaseButton, BaseDialog, IconAlertTriangle, IconCircleCheck, IconExternalLink, PageSection } from '@encomendo/ui'
import { computed, ref } from 'vue'

import { formatDate, formatMoney } from '../../../format'
import { melhorEnvioUrl } from '../../../melhorEnvio'

const props = defineProps<{
  /** enabled is the server's `MELHOR_ENVIO_ENABLED`. */
  enabled: boolean
  state: ShippingConnectionState
  /** connection is the account, for a connected store; null while it could not be read. */
  connection: ShippingConnection | null
  connecting: boolean
  disconnecting: boolean
  notice: string | null
  error: string | null
}>()

const emit = defineEmits<{
  connect: []
  disconnect: []
}>()

const asking = ref(false)

const balance = computed(() => (props.connection?.balance ? formatMoney(props.connection.balance.cents, props.connection.balance.currency) : null))
/** connectedBy is "Conectado por {nome} em {data}." with the date when the API sent it. */
const connectedBy = computed(() => {
  const by = props.connection?.connectedBy
  if (by === undefined) return ''
  const at = props.connection?.connectedAt
  return at === undefined ? `Conectado por ${by.name}.` : `Conectado por ${by.name} em ${formatDate(at)}.`
})

function disconnect(): void {
  asking.value = false
  emit('disconnect')
}
</script>

<template>
  <PageSection
    surface
    :level="3"
    title="Melhor Envio"
    role="group"
    aria-label="Melhor Envio"
  >
    <div class="card">
      <p
        v-if="notice"
        role="status"
        class="strong"
      >
        {{ notice }}
      </p>
      <p
        v-if="error"
        role="alert"
        class="strong error"
      >
        {{ error }}
      </p>

      <p v-if="!enabled">
        O cálculo por transportadora ainda não está disponível. Use a Tabela de frete.
      </p>

      <template v-else-if="state === 'needs_reconnect'">
        <p class="state state--alert">
          <IconAlertTriangle
            :size="18"
            aria-hidden="true"
          />
          <span>Reconecte o Melhor Envio para calcular fretes.</span>
        </p>
        <p class="muted">
          A autorização da conta venceu ou foi retirada. Até reconectar, o cálculo usa só a Tabela de frete e não dá para comprar etiquetas.
        </p>
        <div class="buttons">
          <BaseButton
            :disabled="connecting"
            @click="emit('connect')"
          >
            Reconectar Melhor Envio
          </BaseButton>
          <BaseButton
            variant="quiet"
            :disabled="disconnecting"
            @click="asking = true"
          >
            Desconectar
          </BaseButton>
        </div>
        <p
          v-if="connecting"
          role="status"
          class="muted"
        >
          Abrindo o Melhor Envio…
        </p>
      </template>

      <template v-else-if="state === 'connected'">
        <p class="state state--ready">
          <IconCircleCheck
            :size="18"
            aria-hidden="true"
          />
          <span v-if="connection?.accountEmail">Conectado à conta {{ connection.accountEmail }}</span>
          <span v-else>Conectado</span>
        </p>
        <template v-if="connection !== null">
          <p v-if="connection.accountName">
            {{ connection.accountName }}
          </p>
          <p
            v-if="connection.connectedBy"
            class="muted"
          >
            {{ connectedBy }}
          </p>
        </template>
        <p class="money">
          <template v-if="balance !== null">
            Saldo no Melhor Envio: {{ balance }}
          </template>
          <template v-else>
            Saldo indisponível no momento.
          </template>
        </p>
        <div class="buttons">
          <a
            :href="melhorEnvioUrl"
            target="_blank"
            rel="noopener"
            class="open"
          >
            <IconExternalLink
              :size="16"
              aria-hidden="true"
            />
            Abrir o Melhor Envio
          </a>
          <BaseButton
            variant="quiet"
            :disabled="connecting"
            @click="emit('connect')"
          >
            Reconectar
          </BaseButton>
          <BaseButton
            variant="quiet"
            :disabled="disconnecting"
            @click="asking = true"
          >
            Desconectar
          </BaseButton>
        </div>
        <p
          v-if="connecting"
          role="status"
          class="muted"
        >
          Abrindo o Melhor Envio…
        </p>
      </template>

      <template v-else>
        <p>Calcule o frete dos Correios e de outras transportadoras e compre etiquetas pela conta da loja no Melhor Envio. Você paga só as etiquetas que comprar, com o saldo da conta.</p>
        <div class="buttons">
          <BaseButton
            :disabled="connecting"
            @click="emit('connect')"
          >
            Conectar Melhor Envio
          </BaseButton>
        </div>
        <p
          v-if="connecting"
          role="status"
          class="muted"
        >
          Abrindo o Melhor Envio…
        </p>
        <p class="muted">
          Você entra na sua conta do Melhor Envio e autoriza o Encomendo. Ainda não tem conta? Crie uma no site do Melhor Envio; é grátis.
        </p>
      </template>

      <BaseDialog
        v-if="asking"
        title="Desconectar o Melhor Envio?"
        @close="asking = false"
      >
        <p>Desconectar o Melhor Envio? O Encomendo deixa de calcular fretes e comprar etiquetas por esta conta. As etiquetas já compradas continuam valendo no Melhor Envio.</p>
        <div class="buttons enc-sheet-actions">
          <BaseButton
            variant="primary"
            @click="disconnect"
          >
            Desconectar
          </BaseButton>
          <BaseButton @click="asking = false">
            Voltar
          </BaseButton>
        </div>
      </BaseDialog>
    </div>
  </PageSection>
</template>

<style scoped>
.card {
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
.strong {
  font-weight: 600;
}
.error {
  color: var(--enc-status-alert-text);
}
.money {
  font-weight: 700;
  font-variant-numeric: tabular-nums;
}
.state {
  display: inline-flex;
  align-items: center;
  gap: var(--enc-space-1);
  padding: 2px var(--enc-space-2);
  border-radius: var(--enc-radius-badge);
  font-weight: 600;
}
.state--ready {
  background: var(--enc-status-ready-fill);
  color: var(--enc-status-ready-text);
}
.state--alert {
  background: var(--enc-status-alert-fill);
  color: var(--enc-status-alert-text);
}
.buttons {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: var(--enc-space-2);
}
.open {
  display: inline-flex;
  align-items: center;
  gap: var(--enc-space-1);
  min-height: var(--enc-control-height);
}

@media (max-width: 640px) {
  .card {
    align-items: stretch;
  }
  .buttons {
    flex-direction: column;
    align-items: stretch;
  }
  .open {
    justify-content: center;
  }
}
</style>
