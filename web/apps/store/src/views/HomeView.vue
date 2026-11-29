<script setup lang="ts">
/**
 * HomeView is the store page at `/`: the "Serve em" step when the store
 * marks a field, then "Kits prontos" and "Monte o seu" (two big choices when
 * both are on, the one section directly when only one is), the box "Acompanhar
 * pedido" and "Sobre a loja". Nothing here is an internal setting: the page
 * only holds what the API sends a client.
 */
import { AboutStore, FitsStep } from '@encomendo/storefront'
import { BaseButton } from '@encomendo/ui'
import { computed } from 'vue'
import { useRoute, useRouter } from 'vue-router'

import MonteOSeuView from '../features/monte-o-seu/views/MonteOSeuView.vue'
import AcompanharPedido from '../sections/AcompanharPedido.vue'
import KitsProntos from '../sections/KitsProntos.vue'
import { usePageStore } from '../stores/page'

const page = usePageStore()
const route = useRoute()
const router = useRouter()

const both = computed(() => page.sections.kits && page.sections.build)
const showKits = computed(() => page.sections.kits && (!page.sections.build || route.query.secao === 'kits'))
const showBuild = computed(() => page.sections.build && !page.sections.kits)

function openKit(kitId: string): void {
  void router.push({ name: 'kit', params: { id: kitId } })
}

function openTracking(token: string): void {
  // The state says the link came from the box, so a miss is worded "Não achamos este pedido". It never holds the token.
  void router.push({ name: 'acompanhar', params: { token }, state: { source: 'box' } })
}
</script>

<template>
  <div class="home">
    <FitsStep
      v-if="page.filter"
      :filter="page.filter"
      :selected="page.fitsValue"
      :compact="page.fitsValue !== null"
      :nothing-for-selected="page.nothingForFits"
      @select="page.chooseFits"
    />

    <template v-if="!page.needsFits">
      <p
        v-if="page.catalogLoading && page.catalog === null"
        role="status"
      >
        Carregando a loja…
      </p>
      <div
        v-else-if="page.error"
        role="alert"
      >
        <p>{{ page.error }}</p>
        <BaseButton @click="page.loadCatalog()">
          Tentar de novo
        </BaseButton>
      </div>
      <template v-else-if="page.catalog">
        <ul
          v-if="both"
          class="home__choices"
        >
          <li>
            <RouterLink
              class="home__choice"
              :to="{ name: 'home', query: { secao: 'kits' } }"
            >
              <strong>Kits prontos</strong>
              <span>Escolha um kit montado pela loja.</span>
            </RouterLink>
          </li>
          <li>
            <RouterLink
              class="home__choice"
              :to="{ name: 'monte' }"
            >
              <strong>Monte o seu</strong>
              <span>Escolha {{ page.words.item }} por {{ page.words.item }}.</span>
            </RouterLink>
          </li>
        </ul>
        <KitsProntos
          v-if="showKits"
          :kits="page.catalog.kits"
          :words="page.words"
          :fits-label="page.fitsLabel"
          @open="openKit"
        />
        <MonteOSeuView v-if="showBuild" />
      </template>
    </template>

    <AcompanharPedido
      v-if="page.sections.tracking"
      @open="openTracking"
    />
    <div id="sobre">
      <AboutStore
        v-if="page.page?.info"
        :info="page.page.info"
      />
    </div>
  </div>
</template>

<style scoped>
.home {
  display: flex;
  flex-direction: column;
  gap: 24px;
}
.home__choices {
  display: grid;
  gap: 12px;
  margin: 0;
  padding: 0;
  list-style: none;
}
.home__choice {
  display: flex;
  flex-direction: column;
  gap: 4px;
  min-height: 72px;
  padding: 16px;
  border: 1px solid var(--enc-hairline);
  border-radius: var(--enc-radius-card);
  background: var(--enc-surface);
  color: var(--enc-ink);
  text-decoration: none;
}
.home__choice span {
  color: var(--enc-ink-secondary);
}
@media (min-width: 641px) {
  .home__choices {
    grid-template-columns: 1fr 1fr;
  }
}
</style>
