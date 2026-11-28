<script setup lang="ts">
/**
 * GoogleButton is "Continuar com o Google" through Google Identity Services.
 * It exists only on the `conta` host: Google takes no wildcard origin, so a
 * store page links here instead (docs/adr/0033). It loads Google's script
 * when it mounts, binds the page's single-use nonce, and hands the ID token
 * up. The page asks the API for the nonce; this component only draws.
 */
import { onBeforeUnmount, onMounted, shallowRef, useTemplateRef, watch } from 'vue'

import { type GoogleIdentity, loadGoogleIdentity } from './google'

const props = defineProps<{
  clientId: string
  /** nonce is the one the ID token must carry; a new one means a new attempt. */
  nonce: string | null
}>()

const emit = defineEmits<{ credential: [idToken: string]; unavailable: [] }>()

const target = useTemplateRef<HTMLElement>('target')
const identity = shallowRef<GoogleIdentity | null>(null)
let gone = false

function draw(): void {
  const parent = target.value
  if (identity.value === null || parent === null || props.nonce === null) return
  identity.value.accounts.id.initialize({
    client_id: props.clientId,
    nonce: props.nonce,
    ux_mode: 'popup',
    callback: (response) => emit('credential', response.credential),
  })
  parent.replaceChildren()
  const width = Math.max(200, Math.min(360, parent.clientWidth || 320))
  identity.value.accounts.id.renderButton(parent, { type: 'standard', theme: 'outline', size: 'large', text: 'continue_with', shape: 'rectangular', locale: 'pt-BR', width })
}

onMounted(async () => {
  try {
    const loaded = await loadGoogleIdentity()
    if (gone) return
    identity.value = loaded
    draw()
  } catch {
    if (!gone) emit('unavailable')
  }
})
watch(() => props.nonce, draw)
onBeforeUnmount(() => {
  gone = true
})
</script>

<template>
  <div
    ref="target"
    class="google"
    role="group"
    aria-label="Continuar com o Google"
  />
</template>

<style scoped>
.google {
  display: flex;
  justify-content: center;
  min-height: 44px;
}
</style>
