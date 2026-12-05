<script setup lang="ts">
/**
 * OrdersView is Minhas encomendas at `/minhas-encomendas`, on a store page
 * and on `conta`: one card per order, newest first, with the store, the
 * number, the current step by its client label, the date or "Aguardando o
 * sinal" and "Falta R$ …". An order awaiting its payment at checkout (ADR 0046)
 * shows "Aguardando pagamento" in place of the step and the date. Tapping a card opens its tracking view. Not signed
 * in goes to Entrar. "Seu nome" renames the account, "Sair" ends the
 * session and "Excluir minha conta" deletes the account, after asking: the
 * client then lands on Entrar with "Sua conta foi excluída.".
 */
import { AwaitingPayment, formatMoney, formatWeekdayDate } from '@encomendo/storefront'
import { BaseButton, BaseInput } from '@encomendo/ui'
import { computed, ref, watch } from 'vue'
import { useRouter } from 'vue-router'

import StoreMark from '../../../components/StoreMark.vue'
import { useStoreSlug } from '../../../siteContext'
import { useClientStore } from '../../../stores/client'
import { useTrackingStore } from '../../tracking/store'
import { logoSrc } from '../../tracking/storeLogo'
import { useLoginStore } from '../../login/store'
import DeleteAccountDialog from '../components/DeleteAccountDialog.vue'
import { useOrdersStore } from '../store'
import { useSessionGuard } from '../useSessionGuard'

const client = useClientStore()
const orders = useOrdersStore()
const login = useLoginStore()
const tracking = useTrackingStore()
const router = useRouter()
const slug = useStoreSlug()

const name = ref(client.profile?.name ?? '')
const leftMessage = ref(false)
/** leaving is true from "Sair" on, so the guard does not send a client who just left to Entrar. */
const leaving = ref(false)
useSessionGuard(() => '/minhas-encomendas', () => leaving.value)
const leaveError = ref<string | null>(null)
const confirmingDelete = ref(false)
const deleting = ref(false)
const deleteError = ref<string | null>(null)
const email = computed(() => client.emails[0])

watch(
  () => client.profile,
  (profile) => {
    name.value = profile?.name ?? ''
  },
)

/** start waits for the session to be restored, then reads the orders or sends the client to Entrar. */
async function start(): Promise<void> {
  await client.ensureRestored()
  if (client.signedIn) {
    await orders.load()
    return
  }
  if (!client.restoreFailed) await router.replace({ name: 'entrar', query: { volta: '/minhas-encomendas' } })
}
void start()

async function retry(): Promise<void> {
  await client.retryRestore()
  await start()
}

async function leave(): Promise<void> {
  leaving.value = true
  leaveError.value = await client.signOut()
  if (leaveError.value !== null) {
    leaving.value = false
    return
  }
  // The next client on this device finds no list, no order and no half-typed sign-in.
  orders.reset()
  tracking.reset()
  login.reset()
  leftMessage.value = true
}

/** deleteAccount is "Excluir conta" in the dialog: it signs the client out for good and sends them to Entrar with the message. */
async function deleteAccount(): Promise<void> {
  deleting.value = true
  deleteError.value = null
  // The guard would send a client whose session just ended to Entrar with a `volta`; this goes without one.
  leaving.value = true
  deleteError.value = await client.deleteAccount()
  deleting.value = false
  if (deleteError.value !== null) {
    leaving.value = false
    return
  }
  orders.reset()
  tracking.reset()
  login.reset()
  login.showAccountDeleted()
  await router.replace({ name: 'entrar' })
}

function closeDelete(): void {
  confirmingDelete.value = false
  deleteError.value = null
}

function dateWords(order: { awaitingDeposit: boolean; awaitingPayment?: boolean; cancelled: boolean; deliveryDate?: string }): string | null {
  if (order.cancelled || order.awaitingPayment === true) return null
  if (order.awaitingDeposit) return 'Aguardando o sinal'
  return order.deliveryDate === undefined ? null : `Entrega prevista ${formatWeekdayDate(order.deliveryDate)}`
}
</script>

<template>
  <div class="mine">
    <h2 class="mine__title">
      Minhas encomendas
    </h2>

    <section
      v-if="leftMessage"
      class="mine__left"
    >
      <p role="status">
        Você saiu da sua conta.
      </p>
      <RouterLink
        class="mine__link"
        :to="{ name: 'entrar', query: { volta: '/minhas-encomendas' } }"
      >
        Entrar
      </RouterLink>
    </section>

    <section
      v-else-if="client.restoreFailed && !client.signedIn"
      class="mine__left"
    >
      <p role="alert">
        Sem conexão com o servidor. Confira a internet e tente de novo.
      </p>
      <BaseButton @click="retry">
        Tentar de novo
      </BaseButton>
    </section>

    <template v-else-if="client.signedIn">
      <p
        v-if="email"
        class="mine__account"
      >
        Conta: {{ email }}
      </p>

      <p
        v-if="orders.status === 'loading' || orders.status === 'idle'"
        role="status"
      >
        Carregando suas encomendas…
      </p>
      <section
        v-else-if="orders.status === 'failed'"
        class="mine__left"
      >
        <p role="alert">
          {{ orders.error }}
        </p>
        <BaseButton @click="orders.load()">
          Tentar de novo
        </BaseButton>
      </section>
      <template v-else>
        <p
          v-if="orders.orders.length === 0"
          class="mine__empty"
        >
          Você ainda não tem encomendas aqui. Ao fazer um pedido logado, ou abrir o link de um pedido e tocar em Adicionar às minhas encomendas, ele aparece aqui.
        </p>

        <div
          v-if="orders.stores.length > 1"
          class="mine__chips"
          role="group"
          aria-label="Filtrar por loja"
        >
          <button
            type="button"
            class="mine__chip"
            :aria-pressed="orders.storeFilter === null"
            @click="orders.filterBy(null)"
          >
            Todas
          </button>
          <button
            v-for="store in orders.stores"
            :key="store.slug"
            type="button"
            class="mine__chip"
            :aria-pressed="orders.storeFilter === store.slug"
            @click="orders.filterBy(store.slug)"
          >
            {{ store.name }}
          </button>
        </div>

        <ul
          v-if="orders.visible.length > 0"
          class="mine__list"
        >
          <li
            v-for="order in orders.visible"
            :key="order.id"
          >
            <RouterLink
              class="card"
              :to="{ name: 'minhas-encomenda', params: { id: order.id } }"
            >
              <StoreMark
                :name="order.store.name"
                :logo-url="logoSrc(order.store, slug)"
              />
              <span class="card__number enc-code">{{ order.number }}</span>
              <span
                v-if="!order.cancelled && order.awaitingPayment"
                class="card__step"
              ><AwaitingPayment /></span>
              <span
                v-else
                class="card__step"
              >{{ order.cancelled ? 'Cancelado' : order.step }}</span>
              <span
                v-if="dateWords(order)"
                class="card__date"
              >{{ dateWords(order) }}</span>
              <span
                v-if="!order.cancelled && order.balanceDue.cents > 0"
                class="card__due enc-number"
              >Falta {{ formatMoney(order.balanceDue) }}</span>
            </RouterLink>
          </li>
        </ul>

        <BaseButton
          v-if="orders.nextCursor !== undefined"
          :disabled="orders.loadingMore"
          @click="orders.loadMore()"
        >
          Carregar mais
        </BaseButton>
        <p
          v-if="orders.error && orders.status === 'ready'"
          role="alert"
        >
          {{ orders.error }}
        </p>
      </template>

      <form
        class="mine__name"
        novalidate
        @submit.prevent="orders.rename(name)"
      >
        <BaseInput
          v-model="name"
          label="Seu nome"
          autocomplete="name"
          :error="orders.nameError"
          @input="orders.nameEdited()"
        />
        <BaseButton type="submit">
          Salvar
        </BaseButton>
        <p
          v-if="orders.nameSaved"
          role="status"
        >
          Nome salvo.
        </p>
      </form>

      <BaseButton @click="leave">
        Sair
      </BaseButton>
      <p
        v-if="leaveError"
        role="alert"
      >
        {{ leaveError }}
      </p>
      <BaseButton @click="confirmingDelete = true">
        Excluir minha conta
      </BaseButton>
      <DeleteAccountDialog
        v-if="confirmingDelete"
        :error="deleteError"
        :busy="deleting"
        @confirm="deleteAccount"
        @close="closeDelete"
      />
    </template>
  </div>
</template>

<style scoped>
.mine {
  display: grid;
  gap: 16px;
}
.mine__title {
  margin: 0;
  font-size: 1.5rem;
}
.mine p {
  margin: 0;
}
.mine__left {
  display: grid;
  gap: 12px;
  justify-items: start;
}
.mine__account {
  color: var(--enc-ink-secondary);
  overflow-wrap: anywhere;
}
.mine__chips {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
}
.mine__chip {
  min-height: var(--enc-control-height, 48px);
  padding: 0 14px;
  border: 1px solid var(--enc-secondary-border);
  border-radius: var(--enc-radius-card);
  background: var(--enc-surface);
  color: var(--enc-ink);
  font: inherit;
  font-weight: 600;
  cursor: pointer;
}
.mine__chip[aria-pressed='true'] {
  border-color: var(--enc-ink);
  background: var(--enc-ink);
  color: var(--enc-surface);
}
.mine__list {
  display: grid;
  gap: 12px;
  margin: 0;
  padding: 0;
  list-style: none;
}
.card {
  display: grid;
  gap: 6px;
  min-height: var(--enc-control-height, 48px);
  padding: 12px 16px;
  border: 1px solid var(--enc-hairline);
  border-radius: var(--enc-radius-card);
  background: var(--enc-surface);
  color: var(--enc-ink);
  text-decoration: none;
}
.card__step {
  font-weight: 700;
}
.card__due {
  font-weight: 700;
}
.mine__link {
  display: inline-flex;
  align-items: center;
  min-height: var(--enc-control-height, 48px);
  padding: 0 16px;
  border: 1px solid var(--enc-secondary-border);
  border-radius: var(--enc-radius-card);
  background: var(--enc-surface);
  color: var(--enc-ink);
  font-weight: 600;
  text-decoration: none;
}
.mine__name {
  display: grid;
  gap: 12px;
  justify-items: start;
}
.mine__name > :first-child {
  justify-self: stretch;
}
</style>
