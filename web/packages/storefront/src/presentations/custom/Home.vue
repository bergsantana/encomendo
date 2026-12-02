<script setup lang="ts">
/**
 * CustomHome is the home of the Custom style (`motos_cruiser_1`, ADR 0036):
 * the photo hero, the "Serve em" bar, the "Kits prontos" / "Monte o seu"
 * links, then the catalog as photo category tiles over a grid of item tiles,
 * with the order column beside it on a wide page, then "Acompanhar pedido"
 * and "Sobre a loja". It implements the StoreHome contract (homeContract.ts)
 * and only arranges the shared parts: the cart, the quote and the routes are
 * the app's.
 *
 * Layout follows the `store` container: phone up to 640 px, two catalog
 * columns from 641 px, and from 1100 px three columns with the order column.
 */
import { BaseButton } from '@encomendo/ui'
import { IconStack2, IconTool } from '@tabler/icons-vue'
import { computed, nextTick, ref } from 'vue'

import AboutStore from '../../components/AboutStore.vue'
import { plainClick, type HomeTarget, type StoreHomeEmits, type StoreHomeProps } from '../homeContract'
import CatalogBrowser from '../parts/CatalogBrowser.vue'
import CategoryTiles from '../parts/CategoryTiles.vue'
import FitBar from '../parts/FitBar.vue'
import KitsSection from '../parts/KitsSection.vue'
import OrderAside from '../parts/OrderAside.vue'
import StoreHero from '../parts/StoreHero.vue'
import StoreStrip from '../parts/StoreStrip.vue'
import TrackingBox from '../parts/TrackingBox.vue'

defineOptions({ name: 'CustomHome' })

const props = defineProps<StoreHomeProps>()
const emit = defineEmits<StoreHomeEmits>()

const fitBar = ref<InstanceType<typeof FitBar> | null>(null)
const browser = ref<InstanceType<typeof CatalogBrowser> | null>(null)
/** category is the catalog's chosen category; the tiles and the chips share it. */
const category = ref<string | null>(null)

const sections = computed(() => props.page.sections ?? { kits: false, build: false, tracking: false })
const needsFits = computed(() => props.page.filter !== undefined && !props.fits.answered)
const fitsLabel = computed(() => props.page.filter?.values.find((value) => value.id === props.fits.selected)?.label)
const both = computed(() => sections.value.kits && sections.value.build)
const showKits = computed(() => sections.value.kits && (!sections.value.build || props.view === 'kits'))
const showBuild = computed(() => sections.value.build && !showKits.value)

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
  <div class="custom">
    <div
      v-if="page.hero || page.strip"
      class="custom__lead"
    >
      <StoreHero
        v-if="page.hero"
        :page="page"
        :links="links"
        @navigate="emit('navigate', $event)"
        @section="emit('section', $event)"
        @fit="fitBar?.focus()"
      />
      <StoreStrip
        v-if="page.strip"
        :strip="page.strip"
        @section="emit('section', $event)"
      />
    </div>

    <div class="custom__body">
      <div
        v-if="page.filter || (both && !needsFits)"
        class="custom__bar"
      >
        <FitBar
          v-if="page.filter"
          ref="fitBar"
          class="custom__fit"
          :filter="page.filter"
          :words="page.words"
          :fits="fits"
          @select-fits="emit('selectFits', $event)"
        />
        <ul
          v-if="both && !needsFits"
          class="custom__paths"
        >
          <li>
            <a
              class="custom__path"
              :href="links.kits"
              :aria-current="view === 'kits' ? 'page' : undefined"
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
              class="custom__path"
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
      </div>

      <div
        v-if="!needsFits"
        class="custom__shop"
      >
        <div class="custom__main">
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
            >
              <template #lead>
                <CategoryTiles
                  class="custom__tiles"
                  :categories="catalog.categories"
                  :items="catalog.items"
                  :selected="category"
                  @choose="chooseCategory"
                />
              </template>
            </CatalogBrowser>
          </template>
        </div>
        <!-- Past the fit step the order column is always there: the cart is the client's, whatever the catalog read did. -->
        <OrderAside
          class="custom__aside"
          :cart="cart"
          :sections="sections"
          :order-href="links.order"
          @navigate="emit('navigate', $event)"
        />
      </div>

      <div class="custom__more">
        <TrackingBox
          v-if="sections.tracking"
          class="custom__card"
          :host="trackingHost"
          @open="emit('track', $event)"
        />
        <div id="sobre">
          <AboutStore
            v-if="page.info"
            class="custom__card"
            :info="page.info"
          />
        </div>
      </div>
    </div>
  </div>
</template>

<style scoped>
.custom {
  display: flex;
  flex-direction: column;
  gap: 24px;
  padding-bottom: 32px;
}
.custom__lead {
  display: flex;
  flex-direction: column;
}
.custom__body {
  box-sizing: border-box;
  display: flex;
  flex-direction: column;
  gap: 24px;
  width: 100%;
  max-width: calc(var(--enc-content-max, 1200px) + 32px);
  margin: 0 auto;
  padding: 0 16px;
}
.custom__body:first-child {
  padding-top: 16px;
}
.custom__bar {
  display: flex;
  flex-direction: column;
  gap: 12px;
}
.custom__paths {
  display: grid;
  grid-template-columns: 1fr 1fr;
  gap: 8px;
  margin: 0;
  padding: 0;
  list-style: none;
}
.custom__path {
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
.custom__path[aria-current='page'] {
  border-color: var(--enc-brand, var(--enc-ink));
  box-shadow: inset 0 -4px 0 var(--enc-brand, var(--enc-ink));
  font-weight: 700;
}
/* At 320 px the two paths keep their words on one line; the icons are decoration only. */
@container store (max-width: 360px) {
  .custom__path {
    font-size: 16px;
  }
  .custom__path svg {
    display: none;
  }
}
.custom__tiles {
  margin-bottom: 16px;
}
.custom__shop {
  display: grid;
  gap: 24px;
  align-items: start;
}
.custom__aside {
  display: none;
}
.custom__main :deep(h2),
.custom__more :deep(h2) {
  display: flex;
  align-items: center;
  gap: 12px;
  font-size: 28px;
  line-height: 1.05;
}
/* The short rule before a section title is the style's accent, in the owner's colour. */
.custom__main :deep(h2)::before {
  content: '';
  flex: none;
  width: 32px;
  height: 3px;
  background: var(--enc-brand, var(--enc-ink));
}
.custom__fit :deep(h2) {
  font-size: 28px;
}
.custom__more {
  display: grid;
  gap: 16px;
}
.custom__more :deep(h2) {
  font-size: 24px;
}
.custom__card {
  padding: 16px;
  border: 1px solid var(--enc-hairline);
  border-radius: var(--enc-radius-card);
  background: var(--store-surface, var(--enc-surface));
}
.custom__more > div:empty {
  display: none;
}
@container store (min-width: 641px) {
  .custom__bar {
    flex-direction: row;
    flex-wrap: wrap;
    align-items: center;
  }
  .custom__fit {
    flex: 1 1 420px;
    min-width: 0;
  }
  .custom__paths {
    display: flex;
    flex: 0 0 auto;
    gap: 8px;
  }
  /* Beside the fit bar the paths read as tabs: the current one carries the owner's colour as a rule. */
  .custom__path {
    min-height: var(--enc-control-height, 48px);
    padding: 0 12px;
    border: 0;
    border-bottom: 3px solid transparent;
    border-radius: 0;
    background: none;
  }
  .custom__path:hover {
    border-bottom-color: var(--enc-hairline);
  }
  .custom__path[aria-current='page'] {
    border-bottom-color: var(--enc-brand, var(--enc-ink));
    box-shadow: none;
  }
  .custom__main :deep(h2) {
    font-size: 34px;
  }
  .custom__more {
    grid-template-columns: repeat(2, minmax(0, 1fr));
    align-items: start;
  }
  .custom__card {
    padding: 24px;
  }
}
@container store (min-width: 1100px) {
  .custom__shop {
    grid-template-columns: minmax(0, 1fr) 320px;
  }
  .custom__aside {
    display: grid;
    position: sticky;
    top: 16px;
  }
}
</style>
