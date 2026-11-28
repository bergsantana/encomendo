<script setup lang="ts">
/**
 * TrackingView is "Acompanhar pedido" at `/p/{token}`: the order by its link,
 * with no account needed. Under it, "Adicionar às minhas encomendas": asks to
 * sign in first when the client is anonymous, then adds the order to the
 * account. A link that finds no order says so in the words of where it came
 * from: the store page's box, or a link the store sent (docs/product/
 * design-document.md, Acompanhar pedido). The token is read from the route for
 * the calls and never logged or stored.
 */
import { safeWhatsappUrl } from '@encomendo/storefront'
import { BaseButton } from '@encomendo/ui'
import { computed, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'

import BackLink from '../../../components/BackLink.vue'
import { useStoreSlug } from '../../../siteContext'
import { useClientStore } from '../../../stores/client'
import { usePageStore } from '../../../stores/page'
import { takeClaimNext } from '../claimNext'
import { useTrackingStore } from '../store'
import TrackingDetail from '../TrackingDetail.vue'
import { useNoReferrer } from '../useNoReferrer'

useNoReferrer()

const route = useRoute()
const router = useRouter()
const tracking = useTrackingStore()
const client = useClientStore()
const page = usePageStore()
const slug = useStoreSlug()

const token = computed(() => String(route.params.token ?? ''))
/** fromBox is true when the client pasted the link into the store page's box. It lives in the history entry, never in the URL. */
const fromBox = computed(() => (router.options.history.state as { source?: string }).source === 'box')
const talkUrl = computed(() => safeWhatsappUrl(page.page?.whatsappUrl))

const working = ref(false)
const outcome = ref<{ ok: boolean; message: string } | null>(null)

async function claim(): Promise<void> {
  working.value = true
  outcome.value = await client.claimOrder(token.value)
  working.value = false
}

async function add(): Promise<void> {
  await client.ensureRestored()
  if (!client.signedIn) {
    await router.push({ name: 'entrar', query: { volta: `/p/${token.value}` } })
    return
  }
  await claim()
}

/** claimAfterSignIn adds the order at once when the client came back from Entrar to do exactly that. */
async function claimAfterSignIn(): Promise<void> {
  if (!takeClaimNext(slug)) return
  await client.ensureRestored()
  if (client.signedIn) await claim()
}

// Started in setup, not on mount, so an order read before never shows for a frame.
void tracking.loadByToken(token.value).then(claimAfterSignIn)
watch(token, (next, before) => {
  if (next !== before) {
    outcome.value = null
    void tracking.loadByToken(next)
  }
})
</script>

<template>
  <div class="track">
    <p
      v-if="tracking.status === 'loading' || tracking.status === 'idle'"
      role="status"
    >
      Carregando o pedido…
    </p>

    <section
      v-else-if="tracking.status === 'not_found'"
      class="track__missing"
    >
      <BackLink :to="{ name: 'home' }" />
      <p
        v-if="fromBox"
        role="alert"
      >
        Não achamos este pedido. Confira o link que a loja enviou.
      </p>
      <template v-else>
        <p role="alert">
          Este link não vale mais. Peça o link novo à loja.
        </p>
        <a
          v-if="talkUrl"
          class="track__talk"
          :href="talkUrl"
          target="_blank"
          rel="noopener noreferrer"
        >Falar com a loja</a>
      </template>
    </section>

    <section
      v-else-if="tracking.status === 'failed'"
      class="track__missing"
    >
      <p role="alert">
        {{ tracking.error }}
      </p>
      <BaseButton @click="tracking.loadByToken(token)">
        Tentar de novo
      </BaseButton>
    </section>

    <TrackingDetail
      v-else-if="tracking.tracking"
      :tracking="tracking.tracking"
    >
      <section class="track__claim">
        <p
          v-if="outcome"
          :role="outcome.ok ? 'status' : 'alert'"
        >
          {{ outcome.message }}
        </p>
        <BaseButton
          v-if="!outcome?.ok"
          :disabled="working"
          @click="add"
        >
          Adicionar às minhas encomendas
        </BaseButton>
        <RouterLink
          v-else
          class="track__mine"
          :to="{ name: 'minhas-encomendas' }"
        >
          Ver minhas encomendas
        </RouterLink>
      </section>
    </TrackingDetail>
  </div>
</template>

<style scoped>
.track__missing {
  display: grid;
  gap: 12px;
  justify-items: start;
}
.track__claim {
  display: grid;
  gap: 12px;
  justify-items: start;
}
.track__claim p {
  margin: 0;
}
.track__talk,
.track__mine {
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
</style>
