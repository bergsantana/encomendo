<script setup lang="ts">
/**
 * PixCode is a Pix payment waiting to be paid: the QR code, "Copiar código
 * Pix", the hour the code stops working and the status line the page keeps
 * live while it asks whether the payment arrived. An expired code says so and
 * offers "Gerar outro código". The image is the API's base64 PNG, drawn only
 * when it is plain base64, so nothing but a picture can reach `src`.
 */
import type { StorePix } from '@encomendo/api'
import { formatInstantTime } from '@encomendo/storefront'
import { BaseButton } from '@encomendo/ui'
import { computed } from 'vue'

const props = defineProps<{
  pix: StorePix
  /** expired is the server's flag or the page's own clock having passed `expiresAt`. */
  expired: boolean
  copied: boolean
  copyFailed: boolean
  busy?: boolean
}>()

defineEmits<{ copy: [payload: string]; regenerate: [] }>()

const image = computed(() => (/^[A-Za-z0-9+/]+={0,2}$/.test(props.pix.imagePng) ? `data:image/png;base64,${props.pix.imagePng}` : undefined))
const until = computed(() => (props.pix.expiresAt === undefined ? '' : formatInstantTime(props.pix.expiresAt)))
</script>

<template>
  <div class="pix">
    <template v-if="expired">
      <p
        class="pix__expired"
        role="alert"
      >
        Este código venceu.
      </p>
      <BaseButton
        variant="primary"
        :disabled="busy"
        @click="$emit('regenerate')"
      >
        Gerar outro código
      </BaseButton>
    </template>
    <template v-else>
      <img
        v-if="image"
        class="pix__qr"
        :src="image"
        alt="QR Code do Pix"
        width="220"
        height="220"
      >
      <BaseButton @click="$emit('copy', pix.payload)">
        Copiar código Pix
      </BaseButton>
      <p
        v-if="copied"
        class="pix__copied"
        role="status"
      >
        Código copiado.
      </p>
      <template v-if="copyFailed">
        <p role="alert">
          Não foi possível copiar. Selecione o texto e copie.
        </p>
        <p class="pix__payload">
          {{ pix.payload }}
        </p>
      </template>
      <p v-if="until">
        Este código vale até {{ until }}.
      </p>
      <p
        class="pix__waiting"
        role="status"
      >
        Esperando o pagamento…
      </p>
    </template>
  </div>
</template>

<style scoped>
.pix {
  display: grid;
  gap: 12px;
  justify-items: start;
}
.pix > * {
  margin: 0;
}
.pix__qr {
  max-width: 100%;
  height: auto;
  padding: 8px;
  border: 1px solid var(--enc-hairline);
  border-radius: var(--enc-radius-card);
  /* A QR code needs a light ground to scan, whatever colours the store picked. */
  background: #fff;
  image-rendering: pixelated;
}
.pix__copied,
.pix__expired {
  color: var(--enc-ink);
  font-weight: 600;
}
.pix__payload {
  font-family: var(--enc-font-mono);
  overflow-wrap: anywhere;
}
.pix__waiting {
  color: var(--enc-ink-secondary);
}
</style>
