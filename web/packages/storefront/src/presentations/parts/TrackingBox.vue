<script setup lang="ts">
/**
 * TrackingBox is the "Acompanhar pedido" box of the store page: paste the
 * link the store sent and open it. It only reads the token out of what was
 * pasted and hands it to the parent, which opens `/p/{token}`; the tracking
 * page itself says whether the order exists. A link of another host than
 * `host` never leaves this box.
 */
import { BaseButton, BaseInput } from '@encomendo/ui'
import { ref, useId } from 'vue'

import { trackingToken } from './trackingLink'

const props = defineProps<{
  /** host is the store's own host, such as "altarpm.encomendo.com.br". */
  host: string
}>()

const emit = defineEmits<{ open: [token: string] }>()

const pasted = ref('')
const error = ref<string | null>(null)
const titleId = useId()

function open(): void {
  const token = trackingToken(pasted.value, props.host)
  if (token === null) {
    error.value = 'Não achamos este pedido. Confira o link que a loja enviou.'
    return
  }
  error.value = null
  emit('open', token)
}
</script>

<template>
  <section
    id="acompanhar"
    class="track"
    :aria-labelledby="titleId"
  >
    <h2
      :id="titleId"
      class="track__title"
    >
      Acompanhar pedido
    </h2>
    <form
      class="track__form"
      @submit.prevent="open"
    >
      <BaseInput
        v-model="pasted"
        label="Tem o link do pedido? Cole aqui."
        :error="error"
        autocomplete="off"
      />
      <BaseButton type="submit">
        Abrir
      </BaseButton>
    </form>
  </section>
</template>

<style scoped>
.track__title {
  margin: 0 0 12px;
  font-size: 1.25rem;
}
.track__form {
  display: flex;
  flex-direction: column;
  gap: 12px;
  align-items: flex-start;
}
.track__form > :first-child {
  align-self: stretch;
}
</style>
