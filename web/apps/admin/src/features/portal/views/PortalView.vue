<script setup lang="ts">
/**
 * PortalView is "Página da loja", the builder of the store's public page for
 * the Dono and Admin (`portal:write`; the API checks it again): a preview-first
 * workspace (ADR 0036, ADR 0037). The head holds the state badge, the address
 * and style, the save state and one group of actions ("Abrir", "Copiar" and
 * "Publicar" or "Tirar do ar", both asking first). "Computador" and
 * "Celular" sit with the preview they change, on its own sheet. Under the
 * head the groups "Modelo", "Identidade e cores", "Cabeçalho", "Banner
 * principal", "Faixa", "Catálogo", "Rodapé" and "Informações" sit
 * beside the live preview, each group on a sheet saved with its own "Salvar"
 * (the five look groups share one write, so a "Salvar" there saves every look
 * change; "Importar estilo" and "Exportar estilo" are in "Identidade e cores").
 * A click on a part of the preview opens its group; a refused save opens the
 * group of its first wrong field. By viewport, in CSS: 1360 px and up is a
 * rail of groups, the preview and the group's panel; 901 to 1359 px is the
 * groups as a tab list across the top (it scrolls sideways when eight do not
 * fit), the panel and the preview under it; 900 px and below is one group at a
 * time with the preview behind "Ver prévia", a full-screen sheet that is
 * always a phone. "Computador" needs the three-zone layout (1360 px and up):
 * the preview is a phone anywhere narrower, and the owner's choice is kept for
 * when the window grows again. The draft lives in the store, so closing the
 * sheet keeps every unsaved value. The page's address opens outside the app
 * (in the Android shell too).
 */
import { safeUrl } from '@encomendo/storefront'
import { BaseButton, BaseDialog, PageHeader, PageSection, useMediaQuery } from '@encomendo/ui'
import { storeToRefs } from 'pinia'
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { RouterLink } from 'vue-router'

import { usePermission } from '../../../composables/usePermission'
import { formatWhatsapp } from '../../../phone'
import { useWordsStore } from '../../../words'
import CatalogTabs from '../../catalogo/components/CatalogTabs.vue'
import BannerTab from '../components/BannerTab.vue'
import CatalogTab from '../components/CatalogTab.vue'
import ConfirmDialog from '../components/ConfirmDialog.vue'
import DeviceSwitch, { type Device } from '../components/DeviceSwitch.vue'
import FooterTab from '../components/FooterTab.vue'
import HeaderTab from '../components/HeaderTab.vue'
import ImportStyleDialog from '../components/ImportStyleDialog.vue'
import IdentityTab from '../components/IdentityTab.vue'
import InfoTab from '../components/InfoTab.vue'
import PortalPreview from '../components/PortalPreview.vue'
import PortalToolbar from '../components/PortalToolbar.vue'
import StripTab from '../components/StripTab.vue'
import TemplateTab from '../components/TemplateTab.vue'
import { type EditGroup, type PortalTab, portalTabs } from '../form'
import { usePortalStore } from '../store'
import type { ParsedStyle } from '../styleFile'

const store = usePortalStore()
const { storefront, templates, attributes, whatsappPhone, draft, loadError, previewError, previewData, busy, notice, error, issues, conflict, nothingPublished, suggested, uploading, photoError, copied, presentations, styleName, saveState, availability, groupToFix } =
  storeToRefs(store)
const { words } = storeToRefs(useWordsStore())
const canSettings = usePermission('settings:write')
/** canOpenPayment is the Dono: Configurações › Pagamento is theirs alone (`payment:account`). */
const canOpenPayment = usePermission('payment:account')

const tab = ref<PortalTab>('modelo')
const asking = ref<'publish' | 'unpublish' | null>(null)
const previewOpen = ref(false)
const importing = ref(false)
/** device is the owner's choice for the inline preview's frame; the sheet behind "Ver prévia" is always a phone. */
const device = ref<Device>('phone')
// From 1360 px the rail of groups is vertical (the tabs pattern then moves with ArrowUp and ArrowDown) and the
// preview may be a desktop page. Both are behaviour, not layout: what the preview draws and which keys move.
const rail = useMediaQuery('(min-width: 1360px)')
/** inlineDevice is the frame the inline preview draws: the choice only where there is room for a desktop page, a phone elsewhere. */
const inlineDevice = computed<Device>(() => (rail.value ? device.value : 'phone'))

/** panelTitles are the sheet titles that differ from the group's name in the list. */
const panelTitles: Partial<Record<PortalTab, string>> = { modelo: 'Modelo do negócio' }
const panelTitle = computed(() => panelTitles[tab.value] ?? portalTabs.find((group) => group.id === tab.value)?.label ?? '')

onMounted(() => store.open())
onBeforeUnmount(() => store.stop())

/** keepMessages makes the next change of group leave the messages alone: a refused save opens the group that holds them. */
let keepMessages = false
// A message belongs to the group it came from.
watch(tab, (opened) => {
  if (keepMessages) keepMessages = false
  else store.dismissMessages()
  // Nine groups do not fit one row of tabs: the open one is brought into view.
  void nextTick(() => document.getElementById(`tab-${opened}`)?.scrollIntoView?.({ block: 'nearest', inline: 'nearest' }))
})
watch(groupToFix, (group) => {
  if (group === null || group === tab.value) return
  keepMessages = true
  tab.value = group
})

/**
 * edit opens the group of the part of the preview that was clicked, closes
 * the sheet of the phone preview so the form is what shows, and gives the
 * focus to the group's tab so the keyboard carries on from there.
 */
async function edit(group: EditGroup): Promise<void> {
  previewOpen.value = false
  tab.value = group
  await nextTick()
  document.getElementById(`tab-${group}`)?.focus()
}

/** address is the store page's address when it is a safe `https` link; the API makes it, and this only guards the `href`. */
const address = computed(() => (storefront.value === null ? undefined : safeUrl(storefront.value.address)))
const host = computed(() => (storefront.value === null ? '' : new URL(storefront.value.address).host))
const whatsapp = computed(() => (whatsappPhone.value === null ? null : formatWhatsapp(whatsappPhone.value)))

/** styleKeys are the page styles of the store's Modelo: the ones an imported file's style may be. */
const styleKeys = computed(() => presentations.value.map((style) => style.key))

function importStyle(style: ParsedStyle): void {
  importing.value = false
  store.importStyle(style)
}

/**
 * exportStyle downloads the draft as a style file: a blob link clicked at once,
 * so nothing leaves the browser and the text is never sent.
 */
function exportStyle(): void {
  const { name, text } = store.exportedStyle()
  const url = URL.createObjectURL(new Blob([text], { type: 'application/json' }))
  const link = document.createElement('a')
  link.href = url
  link.download = name
  document.body.append(link)
  link.click()
  link.remove()
  // Revoked a moment later: some browsers start the download after the click returns.
  setTimeout(() => URL.revokeObjectURL(url), 1000)
}

async function confirmed(): Promise<void> {
  const which = asking.value
  asking.value = null
  if (which === 'publish') await store.publish()
  else if (which === 'unpublish') await store.unpublish()
}
</script>

<template>
  <section class="portal">
    <template v-if="loadError">
      <PageHeader title="Página da loja" />
      <p role="alert">
        {{ loadError }}
      </p>
      <BaseButton @click="store.open()">
        Tentar de novo
      </BaseButton>
    </template>
    <template v-else-if="storefront === null || draft === null">
      <PageHeader title="Página da loja" />
      <p class="muted">
        Carregando a página da loja…
      </p>
    </template>

    <template v-else>
      <PortalToolbar
        :host="host"
        :address="address"
        :published="storefront.published"
        :style-name="styleName"
        :save-state="saveState"
        :conflict="conflict ? error : null"
        :copied="copied"
        :busy="busy"
        :takes-orders="storefront.onlinePaymentApproved"
        :can-open-payment="canOpenPayment"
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
        <PageSection
          :id="`panel-${tab}`"
          class="panel"
          :title="panelTitle"
          surface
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
          <IdentityTab
            v-else-if="tab === 'identidade'"
            v-model:colour="draft.colour"
            v-model:presentation-key="draft.presentationKey"
            v-model:theme="draft.theme"
            :storefront="storefront"
            :uploading="uploading"
            :photo-error="photoError"
            :busy="busy"
            :presentations="presentations"
            :issues="issues"
            @upload="(slot, file) => store.uploadPhoto(slot, file)"
            @remove="store.removePhoto($event)"
            @save="store.saveLook()"
            @import-style="importing = true"
            @export-style="exportStyle"
          />
          <HeaderTab
            v-else-if="tab === 'cabecalho'"
            v-model="draft.header"
            :state="availability"
            :issues="issues"
            :busy="busy"
            @save="store.saveLook()"
          />
          <BannerTab
            v-else-if="tab === 'banner'"
            v-model:hero="draft.hero"
            :storefront="storefront"
            :uploading="uploading"
            :photo-error="photoError"
            :busy="busy"
            :styled="draft.presentationKey !== ''"
            :state="availability"
            :filter-attribute-id="draft.sections.filterAttributeId"
            :attributes="attributes"
            :words="words"
            :issues="issues"
            :store-name="previewData?.page.name ?? ''"
            :description="draft.info.description"
            @upload="(slot, file) => store.uploadPhoto(slot, file)"
            @remove="store.removePhoto($event)"
            @save="store.saveLook()"
          />
          <StripTab
            v-else-if="tab === 'faixa'"
            v-model="draft.strip"
            :state="availability"
            :issues="issues"
            :busy="busy"
            @save="store.saveLook()"
          />
          <CatalogTab
            v-else-if="tab === 'catalogo'"
            v-model="draft.sections"
            v-model:display="draft.catalogDisplay"
            :attributes="attributes"
            :words="words"
            :issues="issues"
            :busy="busy"
            :online-payment-approved="storefront?.onlinePaymentApproved === true"
            @save="store.saveSections()"
          />
          <FooterTab
            v-else-if="tab === 'rodape'"
            v-model="draft.footer"
            :storefront="storefront"
            :uploading="uploading"
            :photo-error="photoError"
            :issues="issues"
            :busy="busy"
            :whatsapp="whatsapp"
            :address="draft.info.pickupAddress"
            :can-change-whatsapp="canSettings"
            @upload="(slot, file) => store.uploadPhoto(slot, file)"
            @remove="store.removePhoto($event)"
            @goto="tab = $event"
            @save="store.saveLook()"
          />
          <InfoTab
            v-else
            v-model="draft.info"
            :issues="issues"
            :busy="busy"
            :whatsapp="whatsapp"
            :can-change-whatsapp="canSettings"
            @save="store.saveInfo()"
          />
        </PageSection>

        <aside class="side">
          <PageSection
            class="preview-panel"
            title="Prévia da loja"
            surface
          >
            <template
              v-if="rail"
              #actions
            >
              <DeviceSwitch v-model="device" />
            </template>
            <PortalPreview
              v-if="previewData"
              :page="previewData.page"
              :catalog="previewData.catalog"
              :device="inlineDevice"
              @edit="edit"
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
          </PageSection>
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
        <template v-if="!storefront.onlinePaymentApproved">
          A página ainda não recebe pedidos: falta a conta do Asaas aprovada.
        </template>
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
      <ImportStyleDialog
        v-if="importing"
        :style-keys="styleKeys"
        @apply="importStyle"
        @close="importing = false"
      />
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
            @edit="edit"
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
 * (nine do not all fit beside the menu: the row scrolls, and the open tab is
 * brought into view), the group's panel and the preview under it.
 */
.workspace {
  display: grid;
  /* The preview column holds a 406 px phone frame (390 px and its 8 px bezel) and the sheet's 22 px of edge and padding on each side. */
  grid-template-columns: minmax(0, 1fr) clamp(344px, calc(36vw + 44px), 450px);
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
  /* Nine groups: the row scrolls rather than spilling past the page. */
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
/* The preview's sheet stands on the grey of the bench, so the white page inside it reads as a picture, not a second sheet. */
.preview-panel {
  background: var(--enc-hover);
}
/*
 * The panel is one sheet: the groups of fields inside it are ruled sections,
 * not boxes in a box (a sheet never holds another sheet). The first one sits
 * straight under the sheet's title.
 */
.panel :deep(fieldset) {
  padding: var(--enc-space-3) 0 0;
  border: 0;
  border-top: 1px solid var(--enc-hairline);
  border-radius: 0;
}
.panel :deep(form > fieldset:first-child),
.panel :deep(section > fieldset:first-child) {
  padding-top: 0;
  border-top: 0;
}

/* 1360 px and up: a rail of groups | the preview, dominant | the group's panel. The route lifts the 1200 px cap (meta.wide). */
/*
 * The DOM keeps the panel before the preview, the order below 1360 px, where the
 * panel is drawn first. Here the preview is drawn between them, so Tab reaches
 * "Computador" / "Celular" after the open group's fields: a known mismatch kept
 * so a single DOM order serves every width.
 */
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

/* Phone: every action is a full-width row, and the nine groups scroll sideways with room for a thumb around each word. */
@media (max-width: 640px) {
  .portal {
    align-items: stretch;
  }
  .groups :deep([role='tab']) {
    padding-inline: 12px;
  }
}
.sheet {
  display: flex;
  flex-direction: column;
  gap: 16px;
}
</style>
