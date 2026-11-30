<script setup lang="ts">
/**
 * LoginView is "Entrar" for a client at `/entrar`: Google (on the `conta`
 * host; a store page links there), or an e-mail and the 6-digit code sent to
 * it. Login never blocks ordering or tracking. After signing in it goes, in
 * this order: back to the store page Google came from (on `conta`, a `volta`
 * that passes `parseVolta`); to the page that asked to add its order, when
 * this tab holds a claim intent (docs/product/design-document.md, Acompanhar
 * pedido); to a `volta` path; otherwise to Minhas encomendas. A `volta` is
 * never read as a claim intent, and no tracking token travels in this URL.
 * The page sends no Referer all the same.
 */
import { BaseButton, BaseInput } from '@encomendo/ui'
import { computed, nextTick, onBeforeUnmount, onMounted, ref, useTemplateRef, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'

import { baseDomain, googleClientId, originOf } from '../../../config'
import { leave } from '../../../navigation'
import { useSite } from '../../../siteContext'
import { useClientStore } from '../../../stores/client'
import { peekClaimIntent } from '../../tracking/claimIntent'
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
const emailField = useTemplateRef<{ focus: () => void }>('emailField')
const codeField = useTemplateRef<{ focus: () => void }>('codeField')

const onAccount = site.kind === 'account'
const googleOn = googleClientId !== ''
const slug = site.kind === 'store' ? site.slug : ''

const raw = computed(() => {
  const value = route.query.volta
  return typeof value === 'string' ? value : Array.isArray(value) && typeof value[0] === 'string' ? value[0] : null
})
const volta = computed(() => parseVolta(raw.value, site, baseDomain, (path) => router.resolve(path).name))

const redirecting = ref(false)

/**
 * googleLink opens the Encomendo account page, which signs in with Google and
 * comes back to this store's Entrar. It never carries a path of this page: a
 * claim intent waits in this tab's storage and Entrar reads it when it is
 * back, so no tracking token is ever in a URL here.
 */
const googleLink = computed(() => `${originOf('conta')}/entrar?volta=${encodeURIComponent(`${window.location.origin}/entrar`)}`)

async function proceed(): Promise<void> {
  if (redirecting.value) return
  redirecting.value = true
  const target = volta.value
  if (target?.kind === 'store') {
    leave(target.url)
    return
  }
  const intent = slug === '' ? null : peekClaimIntent(slug)
  const path = intent?.path ?? (target === null ? '/minhas-encomendas' : target.path)
  await router.replace(path)
}

/** focusField moves the keyboard to a field once the step that holds it is on screen. */
async function focusField(field: () => { focus: () => void } | null): Promise<void> {
  await nextTick()
  field()?.focus()
}

/** submitEmail asks for the code; a refusal moves the keyboard to the e-mail field, every time it happens. */
async function submitEmail(): Promise<void> {
  await login.requestCode()
  if (login.emailError !== null) await focusField(() => emailField.value)
}

/** submitCode sends the code; a refusal moves the keyboard to the code field, every time it happens. */
async function submitCode(): Promise<void> {
  await login.verify()
  if (login.codeError !== null) await focusField(() => codeField.value)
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
  (step) => focusField(() => (step === 'code' ? codeField.value : emailField.value)),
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
      Voltando para a loja…
    </p>
    <template v-else>
      <div class="login__intro">
        <!-- Always in the page, so a screen reader hears the text arrive. -->
        <p role="status">
          {{ login.accountDeleted && login.step === 'email' ? 'Sua conta foi excluída.' : '' }}
        </p>
        <p>Para ver todos os seus pedidos, de todas as lojas Encomendo.</p>
      </div>

      <form
        v-if="login.step === 'email'"
        class="login__form"
        novalidate
        @submit.prevent="submitEmail"
      >
        <template v-if="googleOn">
          <GoogleButton
            v-if="onAccount && login.googleReady"
            :client-id="googleClientId"
            :nonce="login.nonce"
            @credential="login.loginWithGoogle"
            @unavailable="login.googleUnavailable()"
          />
          <a
            v-else-if="!onAccount"
            class="login__google"
            :href="googleLink"
          >Continuar com o Google</a>
          <p
            v-if="onAccount ? login.googleReady : true"
            class="login__or"
          >
            ou
          </p>
        </template>
        <BaseInput
          ref="emailField"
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
        @submit.prevent="submitCode"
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
.login__intro {
  display: grid;
  gap: 4px;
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
  color: var(--enc-status-alert-text);
  font-weight: 600;
}
</style>
