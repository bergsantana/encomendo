<script setup lang="ts">
/**
 * WhatsAppCard is the WhatsApp account of Configurações › Anúncios, "WhatsApp
 * para campanhas" (ADR 0043, phase 5), in the states that need no window: not
 * connected, connected with its labelled lines, and needing to reconnect.
 * Always icon and word. Only the Dono (`ads:connect`) gets buttons; everyone
 * else reads the state and the lines. The state, the name's review, the quality,
 * the limit and the billing are the API's; the screen only words them.
 * "Desconectar" asks first, because the campaigns being sent are cancelled.
 * Inside the Android shell "Conectar o WhatsApp" is not offered: Facebook
 * blocks its login in an embedded WebView, so the Dono connects from a browser.
 */
import type { WhatsAppAccount } from '@encomendo/api'
import { BaseButton, BaseDialog, IconAlertTriangle, IconCircleCheck } from '@encomendo/ui'
import { ref } from 'vue'

import { formatMoney } from '../../../format'
import { formatWhatsapp } from '../../../phone'
import { inAndroidShell } from '../../../shell'
import { formatCount, qualityWord, updatedAtLine } from '../../campanhas/labels'

const props = defineProps<{
  account: WhatsAppAccount
  /** canConnect is `ads:connect`: the buttons are drawn only for the Dono. */
  canConnect: boolean
  connecting: boolean
  /** waiting is true while Meta's window is open. */
  waiting: boolean
  disconnecting: boolean
  timeZone: string | undefined
}>()

const emit = defineEmits<{
  connect: []
  disconnect: []
}>()

const asking = ref(false)
/** inShell hides "Conectar o WhatsApp" for the Dono, who connects from a browser instead. */
const inShell = inAndroidShell()

const openInBrowser = 'Para conectar o WhatsApp, abra o Encomendo no navegador.'

function disconnect(): void {
  asking.value = false
  emit('disconnect')
}

/** rate is "R$ 0,32": the estimate per delivered message, as the server sends it. */
function rate(): string {
  return formatMoney(props.account.costPerMessage.cents, props.account.costPerMessage.currency)
}
</script>

<template>
  <div
    class="card"
    role="group"
    aria-label="WhatsApp da loja"
  >
    <template v-if="account.state === 'none'">
      <p>Conecte o WhatsApp da loja para enviar campanhas de novidades a quem pediu para receber.</p>
      <div
        v-if="canConnect && !inShell"
        class="buttons"
      >
        <BaseButton
          :disabled="connecting"
          @click="emit('connect')"
        >
          Conectar o WhatsApp
        </BaseButton>
      </div>
      <p
        v-else-if="canConnect"
        class="muted"
      >
        {{ openInBrowser }}
      </p>
      <p
        v-else
        class="muted"
      >
        Só o dono da loja pode conectar o WhatsApp.
      </p>
      <p class="muted">
        A Meta cobra cada mensagem entregue na conta do WhatsApp da loja, cerca de {{ rate() }} por mensagem. O Encomendo não cobra nada pelas campanhas.
      </p>
    </template>

    <template v-else>
      <p
        v-if="account.state === 'needs_reconnect'"
        class="state state--alert"
      >
        <IconAlertTriangle
          :size="18"
          aria-hidden="true"
        />
        <span>A Meta pediu para conectar o WhatsApp de novo.</span>
      </p>
      <p
        v-else
        class="state state--ready"
      >
        <IconCircleCheck
          :size="18"
          aria-hidden="true"
        />
        <span>WhatsApp conectado</span>
      </p>

      <dl class="lines">
        <div v-if="account.phone">
          <dt>Número</dt>
          <dd>{{ formatWhatsapp(account.phone) }}</dd>
        </div>
        <div v-if="account.displayName">
          <dt>Nome exibido</dt>
          <dd>
            {{ account.displayName }}
            <span
              v-if="account.nameStatus === 'pending'"
              class="muted"
            >Em análise pela Meta</span>
            <span
              v-else-if="account.nameStatus === 'rejected'"
              class="alert"
            >Recusado pela Meta. Corrija no WhatsApp Manager da Meta.</span>
          </dd>
        </div>
        <div v-if="account.quality">
          <dt>Qualidade</dt>
          <dd>
            {{ qualityWord[account.quality] }}
            <span
              v-if="account.quality === 'low'"
              class="alert"
            >Muitas pessoas bloquearam ou denunciaram as mensagens. Envie menos e só para quem pediu.</span>
          </dd>
        </div>
        <div v-if="account.messagingLimit !== undefined">
          <dt>Limite de envio</dt>
          <dd>
            {{ account.messagingLimit === null ? 'Sem limite' : `${formatCount(account.messagingLimit)} pessoas por dia` }}
            <span class="muted">A Meta aumenta o limite quando a loja verifica a empresa na Meta e as mensagens são bem recebidas.</span>
          </dd>
        </div>
        <div v-if="account.billingReady !== undefined">
          <dt>Pagamento na Meta</dt>
          <dd v-if="account.billingReady">
            Cadastrado
          </dd>
          <dd
            v-else
            class="alert"
          >
            Falta cadastrar a forma de pagamento na conta do WhatsApp na Meta. Sem ela, as campanhas não são enviadas.
          </dd>
        </div>
        <div v-if="account.coexistence !== undefined">
          <dt>App WhatsApp Business</dt>
          <dd>
            {{ account.coexistence ? 'Este número continua no app WhatsApp Business. As respostas às campanhas chegam lá.' : 'Este número não está no app WhatsApp Business. O Encomendo não mostra respostas: ele só lê quem responde Parar.' }}
          </dd>
        </div>
      </dl>
      <p
        v-if="account.checkedAt"
        class="muted"
      >
        {{ updatedAtLine(account.checkedAt, timeZone) }}
      </p>

      <div
        v-if="canConnect"
        class="buttons"
      >
        <BaseButton
          v-if="account.state === 'needs_reconnect' && !inShell"
          :disabled="connecting"
          @click="emit('connect')"
        >
          Conectar o WhatsApp
        </BaseButton>
        <p
          v-else-if="account.state === 'needs_reconnect'"
          class="muted"
        >
          {{ openInBrowser }}
        </p>
        <BaseButton
          variant="quiet"
          :disabled="disconnecting"
          @click="asking = true"
        >
          Desconectar
        </BaseButton>
      </div>
    </template>

    <p
      v-if="waiting"
      role="status"
      class="muted"
    >
      Termine a conexão na janela da Meta.
    </p>

    <BaseDialog
      v-if="asking"
      title="Desconectar o WhatsApp?"
      @close="asking = false"
    >
      <p>Desconectar o WhatsApp? As campanhas em envio são canceladas. Os modelos, as campanhas e os aceites continuam guardados.</p>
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
</template>

<style scoped>
.card {
  display: flex;
  flex-direction: column;
  align-items: flex-start;
  gap: var(--enc-space-2);
}
p,
dl,
dd {
  margin: 0;
}
.muted {
  color: var(--enc-ink-secondary);
}
.alert {
  color: var(--enc-status-alert-text);
  font-weight: 600;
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
.lines {
  display: flex;
  flex-direction: column;
  gap: var(--enc-space-2);
}
.lines dt {
  color: var(--enc-ink-secondary);
}
.lines dd {
  font-weight: 600;
  overflow-wrap: anywhere;
}
.lines dd span {
  display: block;
  font-weight: 400;
}
.lines dd .alert {
  font-weight: 600;
}
.buttons {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: var(--enc-space-2);
}

@media (max-width: 640px) {
  .card {
    align-items: stretch;
  }
}
</style>
