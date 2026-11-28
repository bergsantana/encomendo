<script setup lang="ts">
/**
 * LoginView is "Entrar" for a client at `/entrar`: Google (on the `conta`
 * host; a store page links there), or an e-mail and the 6-digit code sent to
 * it. Login never blocks ordering or tracking. After signing in it goes to the
 * `volta` it was opened with, when that passes `parseVolta`, and otherwise to
 * Minhas encomendas. Coming back from the confirmation or a `/p/` link it asks
 * that page to add the order to the account. The page's URL may hold a
 * tracking link, so it sends no Referer.
 */
import { BaseButton, BaseInput } from '@encomendo/ui'
import { computed, nextTick, onBeforeUnmount, onMounted, ref, useTemplateRef, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'

import { baseDomain, googleClientId, originOf } from '../../../config'
import { leave } from '../../../navigation'
import { useSite } from '../../../siteContext'
import { useClientStore } from '../../../stores/client'
import { usePageStore } from '../../../stores/page'
import { isClaimablePath, markClaimNext } from '../../tracking/claimNext'
import { useNoReferrer } from '../../tracking/useNoReferrer'
import GoogleButton from '../GoogleButton.vue'
import { useLoginStore } from '../store'
import { parseVolta } from '../volta'

useNoReferrer()

const route = useRoute()
const router = useRouter()
const site = useSite()
const client = useClientStore()
const login = useLoginStore()
const page = usePageStore()
const codeField = useTemplateRef<{ focus: () => void }>('codeField')

const onAccount = site.kind === 'account'
const googleOn = googleClientId !== ''
const slug = site.kind === 'store' ? site.slug : ''

const raw = computed(() => {
  const value = route.query.volta
  return typeof value === 'string' ? value : Array.isArray(value) && typeof value[0] === 'string' ? value[0] : null
})
const volta = computed(() => parseVolta(raw.value, site, baseDomain))
const storeName = computed(() => {
  const value = route.query.loja
  const text = typeof value === 'string' ? value.trim().slice(0, 60) : ''
  return text === '' ? 'a loja' : text
})

const redirecting = ref(false)

/** googleLink opens the Encomendo account page, which signs in with Google and comes back to the page the client was on. */
const googleLink = computed(() => {
  const path = volta.value?.kind === 'path' ? volta.value.path : '/'
  const back = `${window.location.origin}${path}`
  const name = page.page?.name
  const loja = name === undefined ? '' : `&loja=${encodeURIComponent(name)}`
  return `${originOf('conta')}/entrar?volta=${encodeURIComponent(back)}${loja}`
})

/** rememberClaim marks, before leaving for Google, that the order should be added when the client returns. */
function rememberClaim(): void {
  if (volta.value?.kind === 'path' && slug !== '' && isClaimablePath(volta.value.path)) markClaimNext(slug)
}

async function proceed(): Promise<void> {
  if (redirecting.value) return
  redirecting.value = true
  const target = volta.value
  if (target?.kind === 'store') {
    leave(target.url)
    return
  }
  const path = target === null ? '/minhas-encomendas' : target.path
  if (slug !== '' && isClaimablePath(path)) markClaimNext(slug)
  await router.replace(path)
}

onMounted(async () => {
  await client.ensureRestored()
  if (client.signedIn) await proceed()
  else if (onAccount && googleOn) await login.prepareGoogle()
})
watch(
  () => client.signedIn,
  (signedIn) => {
    if (signedIn) void proceed()
  },
)
watch(
  () => login.step,
  async (step) => {
    if (step !== 'code') return
    await nextTick()
    codeField.value?.focus()
  },
)
onBeforeUnmount(login.dispose)
</script>

<template>
  <div class="login">
    <h2 class="login__title">
      Entrar
    </h2>
    <p
      v-if="redirecting && volta?.kind === 'store'"
      role="status"
    >
      Voltando para {{ storeName }}…
    </p>
    <template v-else>
      <p>Para ver todos os seus pedidos, de todas as lojas Encomendo.</p>

      <form
        v-if="login.step === 'email'"
        class="login__form"
        novalidate
        @submit.prevent="login.requestCode()"
      >
        <template v-if="googleOn">
          <GoogleButton
            v-if="onAccount && login.googleReady"
            :client-id="googleClientId"
            :nonce="login.nonce"
            @credential="login.loginWithGoogle"
            @unavailable="login.googleReady = false"
          />
          <a
            v-else-if="!onAccount"
            class="login__google"
            :href="googleLink"
            @click="rememberClaim"
          >Continuar com o Google</a>
          <p
            v-if="onAccount ? login.googleReady : true"
            class="login__or"
          >
            ou
          </p>
        </template>
        <BaseInput
          v-model="login.email"
          label="E-mail"
          type="email"
          autocomplete="email"
          inputmode="email"
          :error="login.emailError"
        />
        <BaseButton
          type="submit"
          variant="primary"
          :disabled="login.busy"
        >
          Receber código
        </BaseButton>
      </form>

      <form
        v-else
        class="login__form"
        novalidate
        @submit.prevent="login.verify()"
      >
        <p v-if="login.notice">
          {{ login.notice }}
        </p>
        <p>Enviamos um código de 6 dígitos para {{ login.email }}. Ele vale por 10 minutos.</p>
        <BaseInput
          ref="codeField"
          v-model="login.code"
          label="Código"
          autocomplete="one-time-code"
          inputmode="numeric"
          :error="login.codeError"
        />
        <BaseButton
          type="submit"
          variant="primary"
          :disabled="login.busy"
        >
          Entrar
        </BaseButton>
        <BaseButton
          :disabled="login.resendIn > 0 || login.busy"
          @click="login.resend()"
        >
          {{ login.resendLabel }}
        </BaseButton>
        <BaseButton @click="login.useOtherEmail()">
          Usar outro e-mail
        </BaseButton>
      </form>

      <p
        v-if="login.formError"
        class="login__error"
        role="alert"
      >
        {{ login.formError }}
      </p>
    </template>
  </div>
</template>

<style scoped>
.login {
  display: grid;
  gap: 12px;
}
.login__title {
  margin: 0;
  font-size: 1.5rem;
}
.login p {
  margin: 0;
}
.login__form {
  display: grid;
  gap: 12px;
}
.login__or {
  text-align: center;
  color: var(--enc-ink-secondary);
}
.login__google {
  display: flex;
  align-items: center;
  justify-content: center;
  min-height: var(--enc-control-height, 48px);
  border: 1px solid var(--enc-secondary-border);
  border-radius: var(--enc-radius-card);
  background: var(--enc-surface);
  color: var(--enc-ink);
  font-weight: 600;
  text-decoration: none;
}
.login__error {
  color: var(--enc-danger-text, var(--enc-ink));
  font-weight: 600;
}
</style>
