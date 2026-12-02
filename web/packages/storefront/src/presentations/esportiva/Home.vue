<script setup lang="ts">
/**
 * EsportivaHome is the home of the Esportiva style (`motos_sport`, ADR 0036):
 * a short hero that carries the fit question as a labelled select, a technical
 * category strip, then the catalog with its filters (a column on a wide page, a
 * "Filtrar" sheet on a phone) and the order column beside it on a wide page,
 * then "Acompanhar pedido" and "Sobre a loja". It implements the StoreHome
 * contract (homeContract.ts) and only arranges the shared parts: the cart, the
 * quote, the fits answer and the routes are the app's.
 *
 * Layout follows the `store` container: phone up to 640 px (compact item rows,
 * filters in the sheet), cards from 641 px, and from 1100 px the filter column
 * and the order column.
 */
import { BaseButton, BaseInput } from '@encomendo/ui'
import { IconAdjustmentsHorizontal, IconStack2, IconTool } from '@tabler/icons-vue'
import { computed, ref } from 'vue'

import AboutStore from '../../components/AboutStore.vue'
import { plainClick, type HomeTarget, type StoreHomeEmits, type StoreHomeProps } from '../homeContract'
import CatalogBrowser from '../parts/CatalogBrowser.vue'
import CatalogFilters from '../parts/CatalogFilters.vue'
import CategoryStrip from '../parts/CategoryStrip.vue'
import FilterSheet from '../parts/FilterSheet.vue'
import FitSelect from '../parts/FitSelect.vue'
import { categoryEntries } from '../parts/categoryTiles'
import KitsSection from '../parts/KitsSection.vue'
import OrderAside from '../parts/OrderAside.vue'
import StoreHero from '../parts/StoreHero.vue'
import StoreStrip from '../parts/StoreStrip.vue'
import TrackingBox from '../parts/TrackingBox.vue'

defineOptions({ name: 'EsportivaHome' })

const props = defineProps<StoreHomeProps>()
const emit = defineEmits<StoreHomeEmits>()

const fitSelect = ref<InstanceType<typeof FitSelect> | null>(null)
/** category and search are the catalog's filters; the strip, the column and the sheet all set them. */
const category = ref<string | null>(null)
const search = ref('')
const sheetOpen = ref(false)

const sections = computed(() => props.page.sections ?? { kits: false, build: false, tracking: false })
const needsFits = computed(() => props.page.filter !== undefined && !props.fits.answered)
const fitsLabel = computed(() => props.page.filter?.values.find((value) => value.id === props.fits.selected)?.label)
const both = computed(() => sections.value.kits && sections.value.build)
const showKits = computed(() => sections.value.kits && (!sections.value.build || props.view === 'kits'))
const showBuild = computed(() => sections.value.build && !showKits.value)
/** filterable says the catalog is read and offers filters: only "Monte o seu" has them. */
const filterable = computed(() => showBuild.value && props.catalog !== null && !props.catalogState.error)
/** filterCategories are the categories with an item, the list the strip shows too. */
const filterCategories = computed(() => (props.catalog === null ? [] : categoryEntries(props.catalog.categories, props.catalog.items)))
/** active counts the filters that narrow the list, for "Filtrar (2)". */
const active = computed(() => (category.value === null ? 0 : 1) + (search.value.trim() === '' ? 0 : 1))

function follow(event: MouseEvent, target: HomeTarget): void {
  if (!plainClick(event)) return
  event.preventDefault()
  emit('navigate', target)
}
</script>

<template>
  <div class="sport">
    <StoreHero
      v-if="page.hero"
      :page="page"
      :links="links"
      @navigate="emit('navigate', $event)"
      @section="emit('section', $event)"
      @fit="fitSelect?.focus()"
    >
      <template
        v-if="page.filter"
        #aside
      >
        <FitSelect
          ref="fitSelect"
          :filter="page.filter"
          :fits="fits"
          @select-fits="emit('selectFits', $event)"
        />
      </template>
    </StoreHero>

    <StoreStrip
      v-if="page.strip"
      :class="{ 'sport__strip--attached': page.hero }"
      :strip="page.strip"
      @section="emit('section', $event)"
    />

    <div class="sport__body">
      <FitSelect
        v-if="page.filter && !page.hero"
        ref="fitSelect"
        class="sport__fit"
        :filter="page.filter"
        :fits="fits"
        @select-fits="emit('selectFits', $event)"
      />

      <template v-if="!needsFits">
        <ul
          v-if="both"
          class="sport__paths"
        >
          <li>
            <a
              class="sport__path"
              :href="links.kits"
              :aria-current="showKits ? 'page' : undefined"
              @click="follow($event, 'kits')"
            >
              <IconStack2
                :size="22"
                aria-hidden="true"
              />
              Kits prontos
            </a>
          </li>
          <li>
            <a
              class="sport__path"
              :href="links.build"
              :aria-current="showBuild ? 'page' : undefined"
              @click="follow($event, 'build')"
            >
              <IconTool
                :size="22"
                aria-hidden="true"
              />
              Monte o seu
            </a>
          </li>
        </ul>

        <CategoryStrip
          v-if="filterable && catalog"
          v-model:category="category"
          :categories="catalog.categories"
          :items="catalog.items"
        />
        <div
          class="sport__shop"
          :class="{ 'sport__shop--filters': filterable }"
        >
          <div class="sport__main">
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
              <KitsSection
                v-if="showKits"
                variant="row"
                :kits="catalog.kits"
                :words="page.words"
                :fits-label="fitsLabel"
                :display="page.catalogDisplay"
                @open="emit('openKit', $event)"
              />
              <CatalogBrowser
                v-if="showBuild"
                v-model:category="category"
                v-model:search="search"
                bare
                variant="row"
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
              >
                <template #lead>
                  <div class="sport__toolbar">
                    <BaseInput
                      v-model="search"
                      :label="`Buscar ${page.words.item}`"
                    />
                    <BaseButton
                      class="sport__filter"
                      @click="sheetOpen = true"
                    >
                      <IconAdjustmentsHorizontal
                        :size="20"
                        aria-hidden="true"
                      />
                      {{ active > 0 ? `Filtrar (${active})` : 'Filtrar' }}
                    </BaseButton>
                  </div>
                </template>
              </CatalogBrowser>
            </template>
          </div>
          <!-- After the catalog in reading order; the grid areas put it on the left of a wide page. -->
          <aside
            v-if="filterable && catalog"
            class="sport__filters"
            aria-label="Filtros"
          >
            <CatalogFilters
              v-model:category="category"
              v-model:search="search"
              :categories="filterCategories"
              :words="page.words"
            />
          </aside>
          <!-- Past the fit step the order column is always there: the cart is the client's, whatever the catalog read did. -->
          <OrderAside
            class="sport__aside"
            :cart="cart"
            :sections="sections"
            :order-href="links.order"
            @navigate="emit('navigate', $event)"
          />
        </div>
      </template>

      <div class="sport__more">
        <TrackingBox
          v-if="sections.tracking"
          class="sport__card"
          :host="trackingHost"
          @open="emit('track', $event)"
        />
        <div id="sobre">
          <AboutStore
            v-if="page.info"
            class="sport__card"
            :info="page.info"
          />
        </div>
      </div>
    </div>

    <FilterSheet
      v-if="sheetOpen && catalog"
      v-model:category="category"
      v-model:search="search"
      :categories="catalog.categories"
      :words="page.words"
      @close="sheetOpen = false"
    />
  </div>
</template>

<style scoped>
/* Under the banner the strip is its edge: it takes back the gap above it. */
.sport__strip--attached {
  margin-top: -24px;
}
.sport {
  display: flex;
  flex-direction: column;
  gap: 24px;
  padding-bottom: 32px;
}
/* A short hero: the photo is the mood, the fit question is the point. */
.sport :deep(.hero--photo) {
  min-height: 220px;
}
.sport :deep(.hero__panel) {
  padding-top: 20px;
  padding-bottom: 20px;
}
.sport :deep(.hero__title) {
  font-size: 30px;
}
.sport__body {
  box-sizing: border-box;
  display: flex;
  flex-direction: column;
  gap: 24px;
  width: 100%;
  max-width: calc(var(--enc-content-max, 1200px) + 32px);
  margin: 0 auto;
  padding: 0 16px;
}
.sport__body:first-child {
  padding-top: 16px;
}
.sport__fit {
  padding: 16px;
  border-radius: var(--enc-radius-card);
  background: #1b1d20;
}
.sport__paths {
  display: grid;
  grid-template-columns: 1fr 1fr;
  gap: 8px;
  margin: 0;
  padding: 0;
  list-style: none;
}
.sport__path {
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 8px;
  box-sizing: border-box;
  height: 100%;
  min-height: 52px;
  padding: 0 12px;
  border: 2px solid var(--enc-ink);
  border-radius: var(--enc-radius-card);
  background: var(--store-surface, var(--enc-surface));
  color: var(--enc-ink);
  font-weight: 600;
  font-size: 17px;
  text-align: center;
  text-decoration: none;
}
/* The current path is told by the owner's colour on its edge and a heavier word, never by a filled button: the hero and the order column own the filled ones. */
.sport__path[aria-current='page'] {
  border-color: var(--enc-brand, var(--enc-ink));
  box-shadow: inset 0 -4px 0 var(--enc-brand, var(--enc-ink));
  font-weight: 700;
}
/* At 320 px the two paths keep their words on one line; the icons are decoration only. */
@container store (max-width: 360px) {
  .sport__path {
    font-size: 16px;
  }
  .sport__path svg {
    display: none;
  }
}
.sport__shop {
  display: grid;
  gap: 24px;
  align-items: start;
}
.sport__filters,
.sport__aside {
  display: none;
}
.sport__toolbar {
  display: grid;
  grid-template-columns: minmax(0, 1fr) auto;
  align-items: end;
  gap: 8px;
  margin-bottom: 12px;
}
.sport__filter {
  min-height: 48px;
}
.sport__filter :deep(svg) {
  margin-right: 6px;
}
/* The accent before a section title is a slanted bar in the owner's colour: sharp, technical. */
.sport__main :deep(h2),
.sport__more :deep(h2) {
  display: flex;
  align-items: center;
  gap: 12px;
  font-size: 28px;
  line-height: 1.05;
}
.sport__main :deep(h2)::before {
  content: '';
  flex: none;
  width: 8px;
  height: 0.9em;
  background: var(--enc-brand, var(--enc-ink));
  transform: skewX(-18deg);
}
.sport__more {
  display: grid;
  gap: 16px;
}
.sport__more :deep(h2) {
  font-size: 24px;
}
.sport__card {
  padding: 16px;
  border: 1px solid var(--enc-hairline);
  border-radius: var(--enc-radius-card);
  background: var(--store-surface, var(--enc-surface));
}
.sport__more > div:empty {
  display: none;
}
@container store (min-width: 641px) {
  .sport :deep(.hero--photo) {
    min-height: 300px;
  }
  .sport :deep(.hero__title) {
    font-size: 44px;
  }
  .sport__paths {
    display: flex;
    justify-content: flex-start;
  }
  .sport__path {
    min-height: var(--enc-control-height, 48px);
    padding: 0 20px;
  }
  .sport__more {
    grid-template-columns: repeat(2, minmax(0, 1fr));
    align-items: start;
  }
  .sport__card {
    padding: 24px;
  }
}
@container store (min-width: 1100px) {
  .sport :deep(.hero--photo) {
    min-height: 320px;
  }
  .sport :deep(.hero__title) {
    font-size: 52px;
  }
  .sport__shop {
    grid-template-columns: minmax(0, 1fr) 320px;
    grid-template-areas: 'main aside';
  }
  .sport__shop--filters {
    grid-template-columns: 220px minmax(0, 1fr) 320px;
    grid-template-areas: 'filters main aside';
  }
  .sport__main {
    grid-area: main;
  }
  .sport__filters {
    grid-area: filters;
    display: block;
    padding: 16px;
    border: 1px solid var(--enc-hairline);
    border-radius: var(--enc-radius-card);
    background: var(--store-surface, var(--enc-surface));
  }
  .sport__aside {
    grid-area: aside;
    display: grid;
    position: sticky;
    top: 16px;
  }
  .sport__toolbar {
    display: none;
  }
}
</style>
