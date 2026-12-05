<script setup lang="ts">
/**
 * PaysAtCheckoutSuggestion is the suggestion to a store that asks no sinal and
 * never chose "Pagar ao fazer o pedido" (ADR 0046): "Ligar" turns the option
 * on and "Agora não" saves it off, which ends the suggestion for good. Each is
 * saved at once, apart from the form's own "Salvar". The server decides when
 * it shows (`paysAtCheckoutSuggested`); this only words it.
 */
import { BaseButton } from '@encomendo/ui'

defineProps<{
  busy: boolean
  /** error is why the last choice was refused, in words. */
  error: string | null
}>()

defineEmits<{ choose: [on: boolean] }>()
</script>

<template>
  <div
    class="suggestion"
    role="group"
    aria-label="Sugestão: pagar ao fazer o pedido"
  >
    <p>Sua loja não pede sinal. Quer que o cliente pague ao fazer o pedido? Assim o pedido só entra na fila depois de pago.</p>
    <p
      v-if="error"
      role="alert"
      class="suggestion__error"
    >
      {{ error }}
    </p>
    <div class="suggestion__buttons">
      <BaseButton
        :disabled="busy"
        @click="$emit('choose', true)"
      >
        Ligar
      </BaseButton>
      <BaseButton
        variant="quiet"
        :disabled="busy"
        @click="$emit('choose', false)"
      >
        Agora não
      </BaseButton>
    </div>
  </div>
</template>

<style scoped>
.suggestion {
  display: flex;
  flex-direction: column;
  gap: var(--enc-space-2);
  padding: var(--enc-space-3);
  border: 1px solid var(--enc-hairline);
  border-radius: var(--enc-radius-card);
  background: var(--enc-surface-tint);
}
.suggestion p {
  margin: 0;
}
.suggestion__error {
  color: var(--enc-status-alert-text);
  font-weight: 600;
}
.suggestion__buttons {
  display: flex;
  flex-wrap: wrap;
  gap: var(--enc-space-2);
}
@media (max-width: 640px) {
  .suggestion__buttons > .enc-button {
    flex: 1 1 100%;
  }
}
</style>
