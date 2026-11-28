<script setup lang="ts">
/**
 * PortalPreview is the store page as clients would see it, at phone width
 * (390 px) inside a phone frame, built from the same components as the store
 * app (`@encomendo/storefront`). It shows the published catalog under the form
 * as it stands, saved or not. It is a picture: nothing in it can be clicked or
 * reached with the keyboard, so a "Falar com a loja" in it never leaves the
 * builder.
 */
import type { StoreCatalog, StorePage } from '@encomendo/api'
import { AboutStore, FitsStep, ItemCard, KitCard, StoreHeader, brandStyle } from '@encomendo/storefront'
import { BaseButton } from '@encomendo/ui'
import { computed } from 'vue'

const props = defineProps<{
  page: StorePage
  catalog: StoreCatalog
}>()

/** shown is how many kits and items of the catalog the picture holds; the real page lists them all. */
const shown = 3

const kits = computed(() => props.catalog.kits.slice(0, shown))
const items = computed(() => props.catalog.items.slice(0, shown))
const sections = computed(() => props.page.sections ?? { kits: true, build: true, tracking: true })
const style = computed(() => brandStyle(props.page.colour))
</script>

<template>
  <div
    class="preview"
    role="region"
    aria-label="Prévia da página da loja"
  >
    <p class="hint">
      Prévia: mostra só o que está marcado No portal.
    </p>
    <div class="frame">
      <div
        class="screen enc-density-store"
        :style="style"
        inert
      >
        <StoreHeader
          :name="page.name"
          :colour="page.colour"
          :description="page.info?.description"
          :logo-url="page.logo?.url"
          :cover-url="page.cover?.url"
          :whatsapp-url="page.whatsappUrl"
        />
        <div class="content">
          <FitsStep
            v-if="page.filter"
            :filter="page.filter"
            :selected="null"
          />
          <div
            v-if="sections.kits && sections.build"
            class="choices"
          >
            <div class="choice">
              <strong>Kits prontos</strong>
              <span>Escolha um kit montado pela loja.</span>
            </div>
            <div class="choice">
              <strong>Monte o seu</strong>
              <span>Escolha {{ page.words.item }} por {{ page.words.item }}.</span>
            </div>
          </div>
          <template v-if="sections.kits">
            <h2 v-if="!sections.build">
              Kits prontos
            </h2>
            <p
              v-if="kits.length === 0"
              class="empty"
            >
              Nenhum kit no momento.
            </p>
            <KitCard
              v-for="kit in kits"
              :key="kit.id"
              :kit="kit"
              :words="page.words"
            />
          </template>
          <template v-if="sections.build">
            <h2 v-if="!sections.kits">
              Monte o seu
            </h2>
            <p
              v-if="items.length === 0"
              class="empty"
            >
              Nada disponível no momento.
            </p>
            <ItemCard
              v-for="item in items"
              :key="item.id"
              :item="item"
              :quantity="0"
            />
          </template>
          <section
            v-if="sections.tracking"
            class="tracking"
          >
            <h2>Acompanhar pedido</h2>
            <p>Tem o link do pedido? Cole aqui.</p>
            <BaseButton>Abrir</BaseButton>
          </section>
          <AboutStore
            v-if="page.info"
            :info="page.info"
          />
        </div>
      </div>
    </div>
  </div>
</template>

<style scoped>
.preview {
  display: flex;
  flex-direction: column;
  gap: 8px;
}
.hint {
  margin: 0;
  color: var(--enc-ink-secondary);
}
.frame {
  box-sizing: content-box;
  width: 390px;
  max-width: 100%;
  height: 720px;
  max-height: 100%;
  overflow: auto;
  border: 8px solid var(--enc-ink);
  border-radius: 24px;
  background: var(--enc-ground);
}
.screen {
  display: flex;
  flex-direction: column;
  min-height: 100%;
  font-size: 16px;
  pointer-events: none;
}
.content {
  display: flex;
  flex-direction: column;
  gap: 16px;
  padding: 16px;
}
.choices {
  display: grid;
  gap: 8px;
}
.choice {
  display: flex;
  flex-direction: column;
  gap: 4px;
  padding: 16px;
  border: 1px solid var(--enc-hairline);
  border-radius: var(--enc-radius-card);
  background: var(--enc-surface);
}
h2 {
  margin: 0;
  font-size: 18px;
}
.empty,
.tracking p {
  margin: 0;
  color: var(--enc-ink-secondary);
}
.tracking {
  display: flex;
  flex-direction: column;
  align-items: flex-start;
  gap: 8px;
}

@media (max-width: 640px) {
  .frame {
    width: 100%;
    height: auto;
    border-width: 4px;
    border-radius: 16px;
  }
}
</style>
