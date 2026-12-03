<script setup lang="ts">
/**
 * TrackingCode shows a carrier's "Código de rastreio" with "Copiar código" and
 * "Abrir site da transportadora" (ADR 0038). The Correios site takes no code in
 * its address, so "Copiar código" comes first and the site is only a page to
 * paste it in; "Outra" has no site. `layout` picks the sentence: the order and
 * the pedido de compra read "Código de rastreio: {código}" with the carrier
 * after it, and the lists of Compras read "{Transportadora}: {código}". The
 * link is the API's `site`, and is drawn only for an http(s) address.
 */
import type { TrackingRef } from '@encomendo/api'
import { BaseButton, IconCopy, IconExternalLink } from '@encomendo/ui'
import { computed, ref } from 'vue'

import { copyText } from '../clipboard'
import { copiedMessage, copyFailedMessage } from '../shippingLabels'

const props = withDefaults(
  defineProps<{
    tracking: TrackingRef
    layout?: 'code-first' | 'carrier-first'
  }>(),
  { layout: 'code-first' },
)

const message = ref<{ text: string; ok: boolean } | null>(null)

/** site is the carrier's tracking page, only when it is a web address. */
const site = computed(() => {
  if (props.tracking.site === undefined) return null
  try {
    const url = new URL(props.tracking.site)
    return url.protocol === 'https:' || url.protocol === 'http:' ? url.toString() : null
  } catch {
    return null
  }
})

async function copy(): Promise<void> {
  const copied = await copyText(props.tracking.trackingCode)
  message.value = copied ? { text: copiedMessage, ok: true } : { text: copyFailedMessage, ok: false }
}
</script>

<template>
  <div class="tracking">
    <p class="line">
      <template v-if="layout === 'code-first'">
        <span>Código de rastreio: </span><code class="code">{{ tracking.trackingCode }}</code><span> ({{ tracking.carrierName }})</span>
      </template>
      <template v-else>
        <span>{{ tracking.carrierName }}: </span><code class="code">{{ tracking.trackingCode }}</code>
      </template>
    </p>
    <div class="actions">
      <BaseButton
        variant="quiet"
        @click="copy"
      >
        <IconCopy
          :size="16"
          aria-hidden="true"
        />
        Copiar código
      </BaseButton>
      <a
        v-if="site"
        class="site"
        :href="site"
        target="_blank"
        rel="noopener"
      >
        <IconExternalLink
          :size="16"
          aria-hidden="true"
        />
        Abrir site da transportadora
      </a>
    </div>
    <!-- Live regions are in the page before their text, or a screen reader may not announce it. -->
    <div
      class="live"
      aria-live="polite"
    >
      <p
        v-if="message?.ok"
        class="message"
      >
        {{ message.text }}
      </p>
    </div>
    <div
      class="live"
      role="alert"
    >
      <p
        v-if="message && !message.ok"
        class="message error"
      >
        {{ message.text }}
      </p>
    </div>
  </div>
</template>

<style scoped>
.tracking {
  display: flex;
  flex-direction: column;
  align-items: flex-start;
  gap: var(--enc-space-1);
  min-width: 0;
}
p {
  margin: 0;
}
.line {
  overflow-wrap: anywhere;
}
.code {
  font-family: var(--enc-font-mono);
  font-weight: 600;
  user-select: all;
}
.actions {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: var(--enc-space-1) var(--enc-space-3);
}
.site {
  display: inline-flex;
  align-items: center;
  gap: var(--enc-space-1);
  min-height: var(--enc-control-height);
}
.live:empty {
  margin-top: calc(var(--enc-space-1) * -1);
}
.message {
  font-weight: 600;
}
.error {
  color: var(--enc-status-alert-text);
}

@media (max-width: 640px) {
  .tracking {
    align-items: stretch;
  }
  .actions {
    flex-direction: column;
    align-items: stretch;
  }
  .site {
    justify-content: center;
  }
}
</style>
