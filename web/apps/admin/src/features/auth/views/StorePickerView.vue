<script setup lang="ts">
/**
 * StorePickerView is where a member without a store selected lands: right
 * after sign-up (create the first store) or with several stores (choose one).
 * Opening a store is a full page load, so nothing of another store stays in
 * memory. A suspended store stays in the list, marked "Suspensa": choosing it
 * says so and stays here. The page also says so when it is opened from a
 * store that was just suspended (`?suspended=1`, ADR 0022). A store suspended
 * for not paying Encomendo is marked "Pagamento pendente" and can be entered:
 * its Dono lands on Configurações › Plano (ADR 0049).
 */
import { BaseButton, BaseInput, IconClockExclamation, SuspendedBadge } from '@encomendo/ui'
import { storeToRefs } from 'pinia'
import { computed, onMounted, ref, useTemplateRef } from 'vue'
import { useRoute, useRouter } from 'vue-router'

import PaymentTag from '../../../components/PaymentTag.vue'
import AuthCard from '../components/AuthCard.vue'
import { useFirstErrorFocus } from '../../../composables/useFirstErrorFocus'
import { loadPage } from '../../../pageLoad'
import { safeRedirect } from '../../../router/redirect'
import { useSessionStore } from '../../../stores/session'
import { useAuthStore } from '../store'

const auth = useAuthStore()
const { submitting, formError, fieldErrors, loggingOut, logOutError } = storeToRefs(auth)
const { memberships } = storeToRefs(useSessionStore())
const route = useRoute()
const router = useRouter()

const name = ref('')
const slug = ref('')
const focusFirstError = useFirstErrorFocus([
  ['name', useTemplateRef('nameField')],
  ['slug', useTemplateRef('slugField')],
])

const hasStores = computed(() => memberships.value.length > 0)
const storeDomain = import.meta.env.VITE_STORE_BASE_DOMAIN ?? 'encomendo.com.br'
// The contract's Slug rule, only to word the hint: the API still decides.
const slugRule = /^[a-z0-9]+(-[a-z0-9]+)*$/
const linkHint = computed(() => {
  const link = slug.value.trim().toLowerCase()
  const looksValid = link.length >= 3 && link.length <= 40 && slugRule.test(link)
  return looksValid ? `Sua loja ficará em ${link}.${storeDomain}.` : 'Use de 3 a 40 letras minúsculas, números e hífens.'
})

onMounted(() => {
  auth.clearErrors()
  // Only while a store is still suspended, so a reload after a reactivation shows nothing stale.
  if (route.query.suspended === '1' && memberships.value.some((membership) => membership.status === 'suspended')) auth.showSuspended()
})

function openStore(): void {
  // Through the router, whose links never leave this origin, then a full page load.
  const target = safeRedirect(route.query.redirect) ?? { name: 'hoje' }
  loadPage(router.resolve(target).href)
}

async function choose(tenantId: string): Promise<void> {
  if (await auth.chooseStore(tenantId)) openStore()
}

async function create(): Promise<void> {
  if (await auth.createStore({ name: name.value, slug: slug.value })) {
    openStore()
    return
  }
  await focusFirstError(fieldErrors.value)
}
</script>

<template>
  <AuthCard>
    <h1>{{ hasStores ? 'Escolha a loja' : 'Crie sua loja' }}</h1>
    <p
      v-if="formError"
      role="alert"
    >
      {{ formError }}
    </p>
    <ul
      v-if="hasStores"
      class="stores"
    >
      <li
        v-for="membership in memberships"
        :key="membership.tenant.id"
        class="store"
      >
        <BaseButton
          :disabled="submitting"
          :aria-describedby="membership.status === 'suspended' ? `suspended-${membership.tenant.id}` : undefined"
          @click="choose(membership.tenant.id)"
        >
          {{ membership.tenant.name }}
        </BaseButton>
        <span class="store__address">{{ membership.tenant.slug }}.{{ storeDomain }}</span>
        <SuspendedBadge
          v-if="membership.status === 'suspended'"
          :id="`suspended-${membership.tenant.id}`"
        />
        <PaymentTag
          v-else-if="membership.tenant.unpaid === true"
          label="Pagamento pendente"
          :icon="IconClockExclamation"
          tone="waiting"
        />
      </li>
    </ul>
    <form
      novalidate
      :aria-label="hasStores ? 'Criar outra loja' : 'Crie sua loja'"
      @submit.prevent="create"
    >
      <h2 v-if="hasStores">
        Criar outra loja
      </h2>
      <BaseInput
        ref="nameField"
        v-model="name"
        label="Nome da loja"
        autocomplete="organization"
        required
        :error="fieldErrors.name"
      />
      <BaseInput
        ref="slugField"
        v-model="slug"
        label="Link da loja"
        :hint="linkHint"
        required
        :error="fieldErrors.slug"
      />
      <BaseButton
        :variant="hasStores ? 'secondary' : 'primary'"
        type="submit"
        :disabled="submitting"
      >
        Criar loja
      </BaseButton>
    </form>
    <BaseButton
      :disabled="loggingOut"
      @click="auth.logOut()"
    >
      Sair
    </BaseButton>
    <p
      v-if="logOutError"
      role="alert"
    >
      {{ logOutError }}
    </p>
  </AuthCard>
</template>

<style scoped>
.stores {
  display: flex;
  flex-direction: column;
  gap: 8px;
  margin: 0;
  padding: 0;
  list-style: none;
}
.store {
  display: flex;
  align-items: center;
  gap: var(--enc-space-3);
  padding: var(--enc-space-3);
  border-radius: var(--enc-radius-card);
  background: var(--enc-ground);
}
.store__address {
  color: var(--enc-ink-secondary);
  font-family: var(--enc-font-mono);
}

/* Phone: the store's button takes the whole row, its link and badge wrap under it. */
@media (max-width: 640px) {
  .store {
    flex-wrap: wrap;
    gap: 4px 12px;
    margin-bottom: 8px;
  }
  .store > :first-child {
    flex: 1 0 100%;
  }
  .store__address {
    min-width: 0;
    overflow-wrap: anywhere;
  }
}
h2 {
  margin: var(--enc-space-2) 0 0;
  font-size: 16px;
}
</style>
