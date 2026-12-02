<script setup lang="ts">
/**
 * PortalView is "Página da loja", the builder of the store's public page for
 * the Dono and Admin (`portal:write`; the API checks it again): a preview-first
 * workspace (ADR 0036). The toolbar holds the address, the state, the device
 * of the preview and "Publicar" or "Tirar do ar", both asking first. Under it
 * the groups "Modelo", "Aparência", "Seções", "Informações" and "Pagamento"
 * sit beside the live preview, each group saved with its own "Salvar". By
 * viewport, in CSS: 1360 px and up is a rail of groups, the preview and the
 * group's panel; 901 to 1359 px is the groups as a tab list across the top,
 * the panel and the preview under it; 900 px and below is one group at a time
 * with the preview behind "Ver prévia", a full-screen sheet that is always a
 * phone. "Computador" needs the three-zone layout (1360 px and up): the
 * preview is a phone anywhere narrower, and the owner's choice is kept for
 * when the window grows again. The
 * draft lives in the store, so closing the sheet keeps every unsaved value.
 * The page's address opens outside the app (in the Android shell too).
 */
import { safeUrl } from '@encomendo/storefront'
import { BaseButton, BaseDialog, PageHeader, useMediaQuery } from '@encomendo/ui'
import { storeToRefs } from 'pinia'
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { RouterLink } from 'vue-router'

import { usePermission } from '../../../composables/usePermission'
import { formatWhatsapp } from '../../../phone'
import { useWordsStore } from '../../../words'
import CatalogTabs from '../../catalogo/components/CatalogTabs.vue'
import ConfirmDialog from '../components/ConfirmDialog.vue'
import InfoTab from '../components/InfoTab.vue'
import LookTab from '../components/LookTab.vue'
import PixTab from '../components/PixTab.vue'
import PortalPreview from '../components/PortalPreview.vue'
import PortalToolbar, { type Device } from '../components/PortalToolbar.vue'
import SectionsTab from '../components/SectionsTab.vue'
import TemplateTab from '../components/TemplateTab.vue'
import { type PortalTab, portalTabs } from '../form'
import { usePortalStore } from '../store'

const store = usePortalStore()
const { storefront, templates, attributes, whatsappPhone, draft, loadError, previewError, previewData, busy, notice, error, issues, conflict, nothingPublished, suggested, uploading, photoError, copied, presentations, styleName, saveState } =
  storeToRefs(store)
const { words } = storeToRefs(useWordsStore())
const canSettings = usePermission('settings:write')

const tab = ref<PortalTab>('modelo')
const asking = ref<'publish' | 'unpublish' | null>(null)
const previewOpen = ref(false)
/** device is the owner's choice for the inline preview's frame; the sheet behind "Ver prévia" is always a phone. */
const device = ref<Device>('phone')
// From 1360 px the rail of groups is vertical (the tabs pattern then moves with ArrowUp and ArrowDown) and the
// preview may be a desktop page. Both are behaviour, not layout: what the preview draws and which keys move.
const rail = useMediaQuery('(min-width: 1360px)')
/** inlineDevice is the frame the inline preview draws: the choice only where there is room for a desktop page, a phone elsewhere. */
const inlineDevice = computed<Device>(() => (rail.value ? device.value : 'phone'))

onMounted(() => store.open())
onBeforeUnmount(() => store.stop())
// A message belongs to the tab it came from.
watch(tab, () => store.dismissMessages())

/** address is the store page's address when it is a safe `https` link; the API makes it, and this only guards the `href`. */
const address = computed(() => (storefront.value === null ? undefined : safeUrl(storefront.value.address)))
const host = computed(() => (storefront.value === null ? '' : new URL(storefront.value.address).host))
const whatsapp = computed(() => (whatsappPhone.value === null ? null : formatWhatsapp(whatsappPhone.value)))

async function confirmed(): Promise<void> {
  const which = asking.value
  asking.value = null
  if (which === 'publish') await store.publish()
  else if (which === 'unpublish') await store.unpublish()
}
</script>

<template>
  <section class="portal">
    <PageHeader title="Página da loja" />

    <template v-if="loadError">
      <p role="alert">
        {{ loadError }}
      </p>
      <BaseButton @click="store.open()">
        Tentar de novo
      </BaseButton>
    </template>
    <p
      v-else-if="storefront === null || draft === null"
      class="muted"
    >
      Carregando a página da loja…
    </p>

    <template v-else>
      <PortalToolbar
        v-model:device="device"
        :desktop-available="rail"
        :host="host"
        :address="address"
        :published="storefront.published"
        :style-name="styleName"
        :save-state="saveState"
        :conflict="conflict ? error : null"
        :copied="copied"
        :busy="busy"
        @copy="store.copyAddress()"
        @reload="store.reload()"
        @publish="asking = 'publish'"
        @unpublish="asking = 'unpublish'"
        @preview="previewOpen = true"
      />

      <p
        v-if="notice && saveState !== 'saved'"
        role="status"
        class="notice"
      >
        {{ notice }}
      </p>
      <div
        v-if="error && !conflict"
        class="alert"
        role="alert"
      >
        <p>{{ error }}</p>
        <RouterLink
          v-if="nothingPublished"
          :to="{ name: 'catalog' }"
          class="link-button"
        >
          Ir para Catálogo
        </RouterLink>
      </div>

      <div class="workspace">
        <CatalogTabs
          v-model="tab"
          class="groups"
          :tabs="portalTabs"
          label="Seções da página da loja"
          :orientation="rail ? 'vertical' : 'horizontal'"
        />
        <div
          :id="`panel-${tab}`"
          class="panel"
          role="tabpanel"
          :aria-labelledby="`tab-${tab}`"
        >
          <TemplateTab
            v-if="tab === 'modelo'"
            :templates="templates"
            :current-key="storefront.template.key"
            :style-key="storefront.presentationKey !== undefined && styleName !== 'Padrão' ? storefront.presentationKey : ''"
            :style-name="styleName"
            :busy="busy"
            :suggested="suggested"
            :can-settings="canSettings"
            @use="store.useTemplate($event)"
          />
          <LookTab
            v-else-if="tab === 'aparencia'"
            v-model:colour="draft.colour"
            v-model:presentation-key="draft.presentationKey"
            v-model:hero="draft.hero"
            :storefront="storefront"
            :uploading="uploading"
            :photo-error="photoError"
            :busy="busy"
            :presentations="presentations"
            :sections="draft.sections"
            :attributes="attributes"
            :words="words"
            :issues="issues"
            :store-name="previewData?.page.name ?? ''"
            :description="draft.info.description"
            @upload="(slot, file) => store.uploadPhoto(slot, file)"
            @remove="store.removePhoto($event)"
            @save="store.saveLook()"
          />
          <SectionsTab
            v-else-if="tab === 'secoes'"
            v-model="draft.sections"
            :attributes="attributes"
            :words="words"
            :issues="issues"
            :busy="busy"
            @save="store.saveSections()"
          />
          <InfoTab
            v-else-if="tab === 'informacoes'"
            v-model="draft.info"
            :issues="issues"
            :busy="busy"
            :whatsapp="whatsapp"
            :can-change-whatsapp="canSettings"
            @save="store.saveInfo()"
          />
          <PixTab
            v-else
            v-model="draft.pix"
            :issues="issues"
            :busy="busy"
            @save="store.savePix()"
          />
        </div>

        <aside class="side">
          <PortalPreview
            v-if="previewData"
            :page="previewData.page"
            :catalog="previewData.catalog"
            :device="inlineDevice"
          />
          <template v-else-if="previewError">
            <p role="alert">
              {{ previewError }}
            </p>
            <BaseButton @click="store.refreshPreview()">
              Tentar de novo
            </BaseButton>
          </template>
          <p
            v-else
            class="muted"
          >
            Carregando a prévia…
          </p>
        </aside>
      </div>

      <ConfirmDialog
        v-if="asking === 'publish'"
        title="Publicar a página da loja?"
        confirm="Publicar"
        :busy="busy"
        @confirm="confirmed"
        @close="asking = null"
      >
        Ela fica aberta para qualquer pessoa em {{ host }}.
      </ConfirmDialog>
      <ConfirmDialog
        v-if="asking === 'unpublish'"
        title="Tirar a página do ar?"
        confirm="Tirar do ar"
        :busy="busy"
        @confirm="confirmed"
        @close="asking = null"
      >
        Os clientes veem Loja em preparação. Os links de pedidos continuam funcionando.
      </ConfirmDialog>
      <BaseDialog
        v-if="previewOpen"
        title="Prévia da página"
        @close="previewOpen = false"
      >
        <div class="sheet">
          <PortalPreview
            v-if="previewData"
            :page="previewData.page"
            :catalog="previewData.catalog"
            device="phone"
          />
          <p
            v-else-if="previewError"
            role="alert"
          >
            {{ previewError }}
          </p>
          <div class="enc-sheet-actions">
            <BaseButton @click="previewOpen = false">
              Fechar
            </BaseButton>
          </div>
        </div>
      </BaseDialog>
    </template>
  </section>
</template>

<style scoped>
.portal {
  display: flex;
  flex-direction: column;
  align-items: flex-start;
  gap: 16px;
}
p {
  margin: 0;
}
.muted {
  color: var(--enc-ink-secondary);
}
.link-button {
  display: inline-flex;
  align-items: center;
  height: var(--enc-control-height, 32px);
  padding: 0 14px;
  border: 1px solid var(--enc-secondary-border);
  border-radius: var(--enc-radius-card);
  background: var(--enc-surface);
  color: var(--enc-ink);
  font-weight: 600;
  text-decoration: none;
}
.notice {
  font-weight: 600;
}
.alert {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 8px 12px;
  color: var(--enc-status-alert-text);
  font-weight: 600;
}

/*
 * The workspace, by viewport (the admin rule: media queries, no script). The
 * default is 901 to 1359 px: the groups as a tab list across the whole width
 * (all five fit in the 617 px left beside the menu at 901 px, which a column
 * next to the preview would not), the group's panel and the preview under it.
 */
.workspace {
  display: grid;
  grid-template-columns: minmax(0, 1fr) clamp(300px, 36vw, 406px);
  grid-template-areas:
    'groups groups'
    'panel preview';
  grid-template-rows: auto 1fr;
  gap: 16px 24px;
  align-items: start;
  width: 100%;
}
.groups {
  grid-area: groups;
  /* Five groups fit the width at every size from 901 px; the row scrolls rather than spilling should a word grow. */
  min-width: 0;
  overflow-x: auto;
}
@media (min-width: 641px) {
  .groups :deep([role='tab']) {
    flex: none;
  }
}
.groups :deep([role='tab']:focus-visible) {
  outline-offset: -2px;
}
.panel {
  grid-area: panel;
  min-width: 0;
}
.side {
  grid-area: preview;
  position: sticky;
  top: 16px;
  min-width: 0;
}

/* 1360 px and up: a rail of groups | the preview, dominant | the group's panel. The route lifts the 1200 px cap (meta.wide). */
@media (min-width: 1360px) {
  .workspace {
    grid-template-columns: 168px minmax(0, 1fr) 380px;
    grid-template-areas: 'groups preview panel';
    grid-template-rows: auto;
  }
  /* The rail is a column of words, not a scrolling row. */
  .groups {
    overflow-x: visible;
  }
}

/*
 * 900 px and below: one group at a time. The preview no longer fits beside the
 * form (a 390 px frame and its border): it is behind "Ver prévia", as on the
 * phone.
 */
@media (max-width: 900px) {
  .workspace {
    grid-template-columns: minmax(0, 1fr);
    grid-template-areas:
      'groups'
      'panel';
    grid-template-rows: auto;
  }
  .side {
    display: none;
  }
}

/* Phone: every action is a full-width row. */
@media (max-width: 640px) {
  .portal {
    align-items: stretch;
  }
}
.sheet {
  display: flex;
  flex-direction: column;
  gap: 16px;
}
</style>
