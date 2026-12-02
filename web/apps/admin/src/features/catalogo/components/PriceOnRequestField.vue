<script setup lang="ts">
/**
 * PriceOnRequestField is the "Preço sob consulta" checkbox of the item and
 * kit forms, with its hint and the server's message for the flag (ADR 0037).
 * The form hides its price field while it is checked.
 */
import { useId } from 'vue'

defineProps<{
  /** error is the API's message for `priceOnRequest`, such as an item still in a kit. */
  error: string | null
}>()

const onRequest = defineModel<boolean>({ required: true })
const hintId = useId()
const errorId = useId()
</script>

<template>
  <div class="on-request">
    <label class="enc-check">
      <input
        v-model="onRequest"
        type="checkbox"
        :aria-describedby="error ? `${hintId} ${errorId}` : hintId"
        :aria-invalid="error ? true : undefined"
      >
      Preço sob consulta
    </label>
    <p
      :id="hintId"
      class="hint"
    >
      O cliente vê Consultar produto e fala com a loja pelo WhatsApp. Não entra em pedidos nem kits.
    </p>
    <p
      v-if="error"
      :id="errorId"
      class="error"
      role="alert"
    >
      {{ error }}
    </p>
  </div>
</template>

<style scoped>
.on-request {
  display: flex;
  flex-direction: column;
  gap: var(--enc-space-1);
}
.hint,
.error {
  margin: 0 0 0 24px;
}
.hint {
  color: var(--enc-ink-secondary);
}
.error {
  color: var(--enc-status-alert-text);
  font-weight: 600;
}

@media (max-width: 640px) {
  /* Under the checkbox's words: its 24 px box (enc-check, tokens.css) and the 8 px gap. */
  .hint,
  .error {
    margin-left: 32px;
  }
}
</style>
