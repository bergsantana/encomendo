<script setup lang="ts">
/**
 * MetaConnectionCard is the Meta connection of Configurações › Anúncios in
 * the states that need no picker: not connected, connected with the chosen
 * Page, ad account and dataset, needing to reconnect, and (for a role that
 * cannot choose) waiting for the Dono to choose. Always icon and word. Only
 * the Dono (`ads:connect`) gets buttons; everyone else reads the state. The
 * state is the API's; the screen only words it. "Desconectar" asks first,
 * because the ads already running stay in Meta and keep spending. Inside the
 * Android shell "Conectar a Meta" is not offered: Facebook blocks its login in
 * an embedded WebView, so the Dono connects from a browser (ADR 0043). Under
 * the dataset it says how the store page measures orders (phase 4): it asks
 * the clients, sends the orders of those who accept, and, while the connection
 * asks for a new login, keeps them up to 7 days.
 */
import type { MetaConnection } from '@encomendo/api'
import { BaseButton, BaseDialog, IconAlertTriangle, IconCircleCheck } from '@encomendo/ui'
import { ref } from 'vue'

import { inAndroidShell } from '../../../shell'

defineProps<{
  connection: MetaConnection
  /** canConnect is `ads:connect`: the buttons are drawn only for the Dono. */
  canConnect: boolean
  connecting: boolean
  disconnecting: boolean
}>()

const emit = defineEmits<{
  connect: []
  replace: []
  disconnect: []
}>()

const asking = ref(false)
/** inShell hides "Conectar a Meta" for the Dono, who connects from a browser instead. */
const inShell = inAndroidShell()

const openInBrowser = 'Para conectar a Meta, abra o Encomendo no navegador.'

function disconnect(): void {
  asking.value = false
  emit('disconnect')
}
</script>

<template>
  <div
    class="card"
    role="group"
    aria-label="Conta da Meta"
  >
    <template v-if="connection.state === 'needs_reconnect'">
      <p class="state state--alert">
        <IconAlertTriangle
          :size="18"
          aria-hidden="true"
        />
        <span>A Meta pediu para conectar de novo.</span>
      </p>
      <p
        v-if="connection.dataset"
        class="muted"
      >
        Os pedidos esperam até 7 dias pela nova conexão; depois disso, não são enviados.
      </p>
      <div
        v-if="canConnect"
        class="buttons"
      >
        <BaseButton
          v-if="!inShell"
          :disabled="connecting"
          @click="emit('connect')"
        >
          Conectar a Meta
        </BaseButton>
        <p
          v-else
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
      <p
        v-else
        class="muted"
      >
        Só o dono da loja pode conectar a Meta.
      </p>
    </template>

    <template v-else-if="connection.state === 'connected'">
      <p class="state state--ready">
        <IconCircleCheck
          :size="18"
          aria-hidden="true"
        />
        <span>Meta conectada</span>
      </p>
      <dl class="assets">
        <div v-if="connection.page">
          <dt>Página do Facebook</dt>
          <dd>{{ connection.page.name }}</dd>
        </div>
        <div v-if="connection.adAccount">
          <dt>Conta de anúncios</dt>
          <dd>{{ connection.adAccount.name }}</dd>
        </div>
        <div v-if="connection.dataset">
          <dt>Conjunto de dados</dt>
          <dd>{{ connection.dataset.name }}</dd>
        </div>
      </dl>
      <p
        v-if="connection.dataset"
        class="muted"
      >
        Medição de pedidos: a página da loja pede permissão aos clientes. Os pedidos de quem aceitar são enviados à Meta pelo conjunto de dados {{ connection.dataset.name }}. Nunca o CPF ou CNPJ, o endereço ou os itens.
      </p>
      <div
        v-if="canConnect"
        class="buttons"
      >
        <BaseButton
          :disabled="disconnecting"
          @click="emit('replace')"
        >
          Trocar
        </BaseButton>
        <BaseButton
          variant="quiet"
          :disabled="disconnecting"
          @click="asking = true"
        >
          Desconectar
        </BaseButton>
      </div>
    </template>

    <template v-else-if="connection.state === 'choosing'">
      <p class="muted">
        A conexão com a Meta ainda não foi concluída. O dono da loja escolhe a página, a conta de anúncios e o conjunto de dados.
      </p>
    </template>

    <template v-else>
      <p>Conecte a conta da Meta da loja para criar anúncios no Facebook e no Instagram.</p>
      <div
        v-if="canConnect && !inShell"
        class="buttons"
      >
        <BaseButton
          :disabled="connecting"
          @click="emit('connect')"
        >
          Conectar a Meta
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
        Só o dono da loja pode conectar a Meta.
      </p>
    </template>

    <p
      v-if="connecting"
      role="status"
      class="muted"
    >
      Abrindo a Meta…
    </p>

    <BaseDialog
      v-if="asking"
      title="Desconectar a Meta?"
      @close="asking = false"
    >
      <p>Desconectar a Meta? Os anúncios que já estão no ar continuam na Meta até você pausá-los lá.</p>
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
.assets {
  display: flex;
  flex-direction: column;
  gap: var(--enc-space-2);
}
.assets dt {
  color: var(--enc-ink-secondary);
}
.assets dd {
  font-weight: 600;
  overflow-wrap: anywhere;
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
  .buttons {
    flex-direction: column;
    align-items: stretch;
  }
}
</style>
