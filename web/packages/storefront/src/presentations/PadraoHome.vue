<script setup lang="ts">
/**
 * PadraoHome is the home of the Padrão style, the layout every store had
 * before styles: the "Serve em" step when the store marks a field, then "Kits
 * prontos" and "Monte o seu" (two big choices when both are on, the one
 * section directly when only one is), the box "Acompanhar pedido" and "Sobre
 * a loja". The strip ("Faixa"), when the owner has one, sits on top. It implements
 * the StoreHome contract (homeContract.ts).
 */
import { BaseButton } from '@encomendo/ui'
import { computed } from 'vue'

import AboutStore from '../components/AboutStore.vue'
import FitsStep from '../components/FitsStep.vue'
import { plainClick, type HomeTarget, type StoreHomeEmits, type StoreHomeProps } from './homeContract'
import CatalogBrowser from './parts/CatalogBrowser.vue'
import KitsSection from './parts/KitsSection.vue'
import StoreStrip from './parts/StoreStrip.vue'
import TrackingBox from './parts/TrackingBox.vue'

const props = defineProps<StoreHomeProps>()
const emit = defineEmits<StoreHomeEmits>()

const sections = computed(() => props.page.sections ?? { kits: false, build: false, tracking: false })
const needsFits = computed(() => props.page.filter !== undefined && !props.fits.answered)
const fitsLabel = computed(() => props.page.filter?.values.find((value) => value.id === props.fits.selected)?.label)
const both = computed(() => sections.value.kits && sections.value.build)
const showKits = computed(() => sections.value.kits && (!sections.value.build || props.view === 'kits'))
const showBuild = computed(() => sections.value.build && !sections.value.kits)

function follow(event: MouseEvent, target: HomeTarget): void {
  if (!plainClick(event)) return
  event.preventDefault()
  emit('navigate', target)
}
</script>

<template>
  <div class="home">
    <StoreStrip
      v-if="page.strip"
      :strip="page.strip"
      @section="emit('section', $event)"
    />
    <FitsStep
      v-if="page.filter"
      :filter="page.filter"
      :selected="fits.selected"
      :compact="fits.selected !== null"
      :nothing-for-selected="fits.nothingForSelected"
      @select="emit('selectFits', $event)"
    />

    <template v-if="!needsFits">
      <p
        v-if="catalogState.loading && catalog === null"
        role="status"
      >
        Carregando a loja…
      </p>
      <div
        v-else-if="catalogState.error"
        role="alert"
      >
        <p>{{ catalogState.error }}</p>
        <BaseButton @click="emit('retryCatalog')">
          Tentar de novo
        </BaseButton>
      </div>
      <template v-else-if="catalog">
        <ul
          v-if="both"
          class="home__choices"
        >
          <li>
            <a
              class="home__choice"
              :href="links.kits"
              :aria-current="view === 'kits' ? 'page' : undefined"
              @click="follow($event, 'kits')"
            >
              <strong>Kits prontos</strong>
              <span>Escolha um kit montado pela loja.</span>
            </a>
          </li>
          <li>
            <a
              class="home__choice"
              :href="links.build"
              @click="follow($event, 'build')"
            >
              <strong>Monte o seu</strong>
              <span>Escolha {{ page.words.item }} por {{ page.words.item }}.</span>
            </a>
          </li>
        </ul>
        <KitsSection
          v-if="showKits"
          :kits="catalog.kits"
          :words="page.words"
          :fits-label="fitsLabel"
          :display="page.catalogDisplay"
          @open="emit('openKit', $event)"
        />
        <CatalogBrowser
          v-if="showBuild"
          :items="catalog.items"
          :categories="catalog.categories"
          :words="page.words"
          :quantities="cart.quantities"
          :ready-now="cart.readyNow"
          :filtered="fits.selected !== null"
          :display="page.catalogDisplay"
          @add="emit('add', $event)"
          @change="(item, quantity) => emit('change', item, quantity)"
          @open="emit('openItem', $event)"
        />
      </template>
    </template>

    <TrackingBox
      v-if="sections.tracking"
      :host="trackingHost"
      @open="emit('track', $event)"
    />
    <div id="sobre">
      <AboutStore
        v-if="page.info"
        :info="page.info"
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
@container store (min-width: 641px) {
  .home__choices {
    grid-template-columns: 1fr 1fr;
  }
}
</style>
