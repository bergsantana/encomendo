<script setup lang="ts">
/**
 * ClassicaHome is the home of the Clássica style (`motos_cruiser_2`, ADR
 * 0036): the heritage direction. The catalog rail "Catálogo de {peças}" sits
 * beside the photo hero on a wide page (and is a disclosure bar above the
 * hero on a phone), the "Serve em" bar under the hero, then the "Kits
 * prontos" / "Monte o seu" buttons over a curated grid of item tiles with the
 * order column beside it, then "Acompanhar pedido" and "Sobre a loja". It
 * implements the StoreHome contract (homeContract.ts) and only arranges the
 * shared parts: the cart, the quote and the routes are the app's.
 *
 * Layout follows the `store` container: phone up to 640 px, two catalog
 * columns from 641 px, and from 1100 px the rail beside the hero and three
 * columns with the order column. The rail is drawn twice, as a column and as
 * a `<details>` disclosure, and the container query shows exactly one; the
 * hidden one is `display: none`, so it is out of the accessibility tree.
 */
import { BaseButton } from '@encomendo/ui'
import { computed, nextTick, ref } from 'vue'

import AboutStore from '../../components/AboutStore.vue'
import { plainClick, type HomeTarget, type StoreHomeEmits, type StoreHomeProps } from '../homeContract'
import CatalogBrowser from '../parts/CatalogBrowser.vue'
import CategoryRail from '../parts/CategoryRail.vue'
import FitBar from '../parts/FitBar.vue'
import KitsSection from '../parts/KitsSection.vue'
import OrderAside from '../parts/OrderAside.vue'
import StoreHero from '../parts/StoreHero.vue'
import StoreStrip from '../parts/StoreStrip.vue'
import TrackingBox from '../parts/TrackingBox.vue'

defineOptions({ name: 'ClassicaHome' })

const props = defineProps<StoreHomeProps>()
const emit = defineEmits<StoreHomeEmits>()

const fitBar = ref<InstanceType<typeof FitBar> | null>(null)
const browser = ref<InstanceType<typeof CatalogBrowser> | null>(null)
/** category is the catalog's chosen category; the rail and the chips share it. */
const category = ref<string | null>(null)

const sections = computed(() => props.page.sections ?? { kits: false, build: false, tracking: false })
const needsFits = computed(() => props.page.filter !== undefined && !props.fits.answered)
const fitsLabel = computed(() => props.page.filter?.values.find((value) => value.id === props.fits.selected)?.label)
const both = computed(() => sections.value.kits && sections.value.build)
const showKits = computed(() => sections.value.kits && (!sections.value.build || props.view === 'kits'))
const showBuild = computed(() => sections.value.build && !showKits.value)

/** railTitle is "Catálogo de {peças}" with the store's own word for its items. */
const railTitle = computed(() => `Catálogo de ${props.page.words.items.toLocaleLowerCase('pt-BR')}`)
/** railCategories are the categories with something on the page; the kits view lists none, it offers "Monte o seu". */
const railCategories = computed(() => {
  if (!showBuild.value || props.catalog === null) return []
  const { items } = props.catalog
  return props.catalog.categories.filter((entry) => items.some((item) => item.categoryId === entry.id))
})
const hasRail = computed(() => !needsFits.value && props.catalog !== null && (railCategories.value.length > 0 || both.value))

function follow(event: MouseEvent, target: HomeTarget): void {
  if (!plainClick(event)) return
  event.preventDefault()
  emit('navigate', target)
}

async function chooseCategory(categoryId: string): Promise<void> {
  category.value = categoryId
  await nextTick()
  browser.value?.reveal()
}
</script>

<template>
  <div class="classica">
    <div
      class="classica__top"
      :class="{ 'classica__top--rail': hasRail }"
    >
      <template v-if="hasRail">
        <CategoryRail
          v-for="collapsible in [true, false]"
          :key="String(collapsible)"
          class="classica__rail"
          :class="collapsible ? 'classica__rail--disclosure' : 'classica__rail--column'"
          :title="railTitle"
          :categories="railCategories"
          :selected="category"
          :kits="both ? { href: links.kits, current: view === 'kits' } : undefined"
          :build="both && showKits ? { href: links.build } : undefined"
          :collapsible="collapsible"
          @choose="chooseCategory"
          @navigate="emit('navigate', $event)"
        />
      </template>
      <div class="classica__stage">
        <StoreHero
          v-if="page.hero"
          :page="page"
          :links="links"
          @navigate="emit('navigate', $event)"
          @section="emit('section', $event)"
          @fit="fitBar?.focus()"
        />
        <div
          v-if="page.filter"
          class="classica__fit"
        >
          <FitBar
            ref="fitBar"
            :filter="page.filter"
            :words="page.words"
            :fits="fits"
            @select-fits="emit('selectFits', $event)"
          />
        </div>
      </div>
    </div>

    <StoreStrip
      v-if="page.strip"
      :class="{ 'classica__strip--attached': page.hero }"
      :strip="page.strip"
      @section="emit('section', $event)"
    />

    <div class="classica__body">
      <div
        v-if="!needsFits"
        class="classica__shop"
      >
        <div class="classica__main">
          <ul
            v-if="both"
            class="classica__paths"
          >
            <li>
              <a
                class="classica__path"
                :href="links.kits"
                :aria-current="showKits ? 'page' : undefined"
                @click="follow($event, 'kits')"
              >
                Kits prontos
              </a>
            </li>
            <li>
              <a
                class="classica__path"
                :href="links.build"
                :aria-current="showBuild ? 'page' : undefined"
                @click="follow($event, 'build')"
              >
                Monte o seu
              </a>
            </li>
          </ul>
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
              :kits="catalog.kits"
              :words="page.words"
              :fits-label="fitsLabel"
              :display="page.catalogDisplay"
              @open="emit('openKit', $event)"
            />
            <CatalogBrowser
              v-if="showBuild"
              ref="browser"
              v-model:category="category"
              variant="tile"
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
        </div>
        <!-- Past the fit step the order column is always there: the cart is the client's, whatever the catalog read did. -->
        <OrderAside
          class="classica__aside"
          :cart="cart"
          :sections="sections"
          :order-href="links.order"
          @navigate="emit('navigate', $event)"
        />
      </div>

      <div class="classica__more">
        <TrackingBox
          v-if="sections.tracking"
          class="classica__card"
          :host="trackingHost"
          @open="emit('track', $event)"
        />
        <div id="sobre">
          <AboutStore
            v-if="page.info"
            class="classica__card"
            :info="page.info"
          />
        </div>
      </div>
    </div>
  </div>
</template>

<style scoped>
/* Under the banner the strip is its edge: it takes back the gap above it. */
.classica__strip--attached {
  margin-top: -24px;
}
.classica {
  --edge: max(16px, calc((100cqi - 1200px) / 2));
  display: flex;
  flex-direction: column;
  gap: 24px;
  padding-bottom: 32px;
}
.classica__rail--disclosure {
  background: var(--store-surface, var(--enc-surface));
  border-bottom: 1px solid var(--enc-hairline);
}
/* One shape at a time: the column from 1100 px, the disclosure below it. */
.classica__rail--column {
  display: none;
}
.classica__stage {
  display: flex;
  flex-direction: column;
  min-width: 0;
}
/* The fit bar lines up with the 1200 px content, under the hero. */
.classica__fit {
  box-sizing: border-box;
  padding: 16px var(--edge) 0;
}
.classica__top:not(.classica__top--rail) .classica__stage:has(.hero) .classica__fit {
  padding-top: 24px;
}
.classica__body {
  box-sizing: border-box;
  display: flex;
  flex-direction: column;
  gap: 24px;
  width: 100%;
  max-width: calc(var(--enc-content-max, 1200px) + 32px);
  margin: 0 auto;
  padding: 0 16px;
}
.classica__paths {
  display: grid;
  grid-template-columns: 1fr 1fr;
  gap: 8px;
  margin: 0 0 24px;
  padding: 0;
  list-style: none;
}
.classica__path {
  display: flex;
  align-items: center;
  justify-content: center;
  box-sizing: border-box;
  height: 100%;
  min-height: 52px;
  padding: 0 12px;
  border: 2px solid var(--enc-ink);
  border-radius: var(--enc-radius-card);
  background: var(--store-surface, var(--enc-surface));
  color: var(--enc-ink);
  font-family: var(--store-display-font);
  font-weight: 700;
  font-size: 16px;
  text-align: center;
  text-decoration: none;
}
/* The current path is told by the owner's colour on its edge and a heavier word, never by a filled button: the hero and the order column own the filled ones. */
.classica__path[aria-current='page'] {
  border-color: var(--enc-brand, var(--enc-ink));
  box-shadow: inset 0 -4px 0 var(--enc-brand, var(--enc-ink));
  font-weight: 700;
}
.classica__shop {
  display: grid;
  gap: 24px;
  align-items: start;
}
.classica__aside {
  display: none;
}
.classica__main :deep(h2),
.classica__more :deep(h2) {
  display: flex;
  align-items: center;
  gap: 12px;
  font-size: 24px;
  line-height: 1.2;
}
/* The short rule before a section title is the style's accent, in the owner's colour. */
.classica__main :deep(h2)::before {
  content: '';
  flex: none;
  width: 28px;
  height: 2px;
  background: var(--enc-brand, var(--enc-ink));
}
.classica__stage :deep(.hero__title) {
  font-size: 28px;
  line-height: 1.2;
}
.classica__stage :deep(.hero__title)::after {
  display: none;
}
.classica__more {
  display: grid;
  gap: 16px;
}
.classica__card {
  padding: 16px;
  border: 1px solid var(--enc-hairline);
  border-radius: var(--enc-radius-card);
  background: var(--store-surface, var(--enc-surface));
}
.classica__more > div:empty {
  display: none;
}
@container store (min-width: 641px) {
  .classica__paths {
    display: flex;
    gap: 12px;
  }
  .classica__path {
    min-width: 168px;
  }
  .classica__main :deep(h2) {
    font-size: 28px;
  }
  .classica__stage :deep(.hero__title) {
    font-size: 40px;
  }
  .classica__more {
    grid-template-columns: repeat(2, minmax(0, 1fr));
    align-items: start;
  }
  .classica__card {
    padding: 24px;
  }
}
@container store (min-width: 1100px) {
  .classica__top--rail {
    display: grid;
    grid-template-columns: calc(var(--edge) + 248px) minmax(0, 1fr);
  }
  .classica__rail--disclosure {
    display: none;
  }
  .classica__rail--column {
    display: block;
    box-sizing: border-box;
    padding: 28px 24px 24px var(--edge);
    border-right: 1px solid var(--enc-hairline);
  }
  .classica__top--rail .classica__stage :deep(.hero) {
    --hero-content-edge: 40px;
  }
  .classica__top--rail .classica__fit {
    padding-left: 40px;
  }
  .classica__stage :deep(.hero__title) {
    font-size: 48px;
  }
  .classica__shop {
    grid-template-columns: minmax(0, 1fr) 320px;
  }
  /* The rail lists "Kits prontos" and, in the kits view, "Monte o seu": the paths would say them twice. */
  .classica__paths {
    display: none;
  }
  .classica__aside {
    display: grid;
    position: sticky;
    top: 16px;
  }
}
</style>
