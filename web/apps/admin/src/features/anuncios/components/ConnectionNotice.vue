<script setup lang="ts">
/**
 * ConnectionNotice tells the list what is missing at Meta, above the ads
 * already made (they stay listed in any state). Not connected, or Page and ad
 * account not picked yet: "Conecte a Meta em Configurações › Anúncios para
 * criar anúncios." with "Abrir Configurações" for the Dono. Meta asked for a
 * new login: "A Meta pediu para conectar de novo." with "Conectar a Meta" for
 * the Dono, which in the Android app is "Para conectar a Meta, abra o
 * Encomendo no navegador." because Facebook blocks its login in a WebView
 * (ADR 0043). The state is the API's; a connected store shows nothing.
 */
import type { MetaConnection } from '@encomendo/api'
import { BaseButton, IconAlertTriangle } from '@encomendo/ui'
import { RouterLink } from 'vue-router'

import { inAndroidShell } from '../../../shell'

defineProps<{
  connection: MetaConnection | null
  /** canConnect is `ads:connect`: only the Dono gets the buttons. */
  canConnect: boolean
  connecting: boolean
  /** error is the refusal of "Conectar a Meta", if any. */
  error: string | null
}>()

const emit = defineEmits<{ connect: [] }>()

const inShell = inAndroidShell()
</script>

<template>
  <div
    v-if="connection && connection.state !== 'connected'"
    class="notice"
    role="group"
    aria-label="Conta da Meta"
  >
    <template v-if="connection.state === 'needs_reconnect'">
      <p class="state">
        <IconAlertTriangle
          :size="18"
          aria-hidden="true"
        />
        <span>A Meta pediu para conectar de novo.</span>
      </p>
      <template v-if="canConnect">
        <BaseButton
          v-if="!inShell"
          :disabled="connecting"
          @click="emit('connect')"
        >
          Conectar a Meta
        </BaseButton>
        <p v-else>
          Para conectar a Meta, abra o Encomendo no navegador.
        </p>
      </template>
    </template>
    <template v-else>
      <p>Conecte a Meta em Configurações › Anúncios para criar anúncios.</p>
      <RouterLink
        v-if="canConnect"
        class="open"
        :to="{ name: 'settings', hash: '#anuncios' }"
      >
        Abrir Configurações
      </RouterLink>
    </template>
    <p
      v-if="error"
      role="alert"
      class="error"
    >
      {{ error }}
    </p>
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
  min-height: var(--enc-control-height, 32px);
  padding: 0 14px;
  border: 1px solid var(--enc-secondary-border);
  border-radius: var(--enc-radius-card);
  background: var(--enc-surface);
  color: var(--enc-ink);
  font-weight: 600;
  text-decoration: none;
}
.error {
  flex: 1 1 100%;
  color: var(--enc-status-alert-text);
  font-weight: 600;
}

@media (max-width: 640px) {
  .notice {
    flex-direction: column;
    align-items: stretch;
  }
  .open {
    justify-content: center;
  }
}
</style>
