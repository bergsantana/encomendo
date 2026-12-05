<script setup lang="ts">
/**
 * WhatsAppNotice tells the campaigns what is missing at the store's WhatsApp,
 * above the campaigns already made (they stay listed in any state): not
 * connected, "Conecte o WhatsApp em Configurações › Anúncios para enviar
 * campanhas." with "Abrir Configurações" for the Dono, or Meta asked for a new
 * login. The connecting itself lives in Configurações, because it needs a Meta
 * window and, in the Android app, the browser. A connected account shows
 * nothing.
 */
import type { WhatsAppAccount } from '@encomendo/api'
import { IconAlertTriangle } from '@encomendo/ui'
import { RouterLink } from 'vue-router'

defineProps<{
  account: WhatsAppAccount | null
  /** canConnect is `ads:connect`: only the Dono gets the link to Configurações. */
  canConnect: boolean
}>()
</script>

<template>
  <div
    v-if="account && account.state !== 'connected'"
    class="notice"
    role="group"
    aria-label="WhatsApp da loja"
  >
    <p class="state">
      <IconAlertTriangle
        :size="18"
        aria-hidden="true"
      />
      <span v-if="account.state === 'needs_reconnect'">A Meta pediu para conectar o WhatsApp de novo.</span>
      <span v-else>Conecte o WhatsApp em Configurações › Anúncios para enviar campanhas.</span>
    </p>
    <RouterLink
      v-if="canConnect"
      class="open"
      :to="{ name: 'settings', hash: '#anuncios' }"
    >
      Abrir Configurações
    </RouterLink>
  </div>
</template>

<style scoped>
.notice {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: var(--enc-space-2) var(--enc-space-3);
  padding: var(--enc-space-3);
  border: 1px solid var(--enc-hairline);
  border-radius: var(--enc-radius-card);
  background: var(--enc-surface);
}
p {
  margin: 0;
}
.state {
  display: inline-flex;
  align-items: center;
  gap: var(--enc-space-1);
  padding: 2px var(--enc-space-2);
  border-radius: var(--enc-radius-badge);
  background: var(--enc-status-alert-fill);
  color: var(--enc-status-alert-text);
  font-weight: 600;
}
.open {
  display: inline-flex;
  align-items: center;
  min-height: var(--enc-control-height);
}
</style>
