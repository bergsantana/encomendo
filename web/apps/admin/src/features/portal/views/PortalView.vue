<script setup lang="ts">
/**
 * PortalView is "Página da loja", the builder of the store's public page for
 * the Dono and Admin (`portal:write`; the API checks it again). Tabs "Modelo",
 * "Aparência", "Seções", "Informações" and "Pagamento", each saved with its
 * own "Salvar", and "Publicar" or "Tirar do ar" at the top, both asking first.
 * On a desktop the preview sits on the right; on a phone it is a "Ver prévia"
 * button that opens it full screen, as it does below 900 px. The page's address opens outside the app
 * (in the Android shell too).
 */
import { safeUrl } from '@encomendo/storefront'
import { BaseButton, BaseDialog, IconCheck, IconCopy, IconWorldOff, IconX, PageHeader } from '@encomendo/ui'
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
import SectionsTab from '../components/SectionsTab.vue'
import TemplateTab from '../components/TemplateTab.vue'
import { type PortalTab, portalTabs } from '../form'
import { usePortalStore } from '../store'

const store = usePortalStore()
const { storefront, templates, attributes, whatsappPhone, draft, loadError, previewError, previewData, busy, notice, error, issues, conflict, nothingPublished, suggested, uploading, photoError, copied } =
  storeToRefs(store)
const { words } = storeToRefs(useWordsStore())
const canSettings = usePermission('settings:write')

const tab = ref<PortalTab>('modelo')
const asking = ref<'publish' | 'unpublish' | null>(null)
const previewOpen = ref(false)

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
      <header class="head">
        <div class="address">
          <strong class="enc-code">{{ host }}</strong>
          <span
            class="state"
            :class="storefront.published ? 'state--on' : 'state--off'"
          >
            <IconCheck
              v-if="storefront.published"
              :size="14"
              aria-hidden="true"
            />
            <IconX
              v-else
              :size="14"
              aria-hidden="true"
            />
            {{ storefront.published ? 'Publicada' : 'Fora do ar' }}
          </span>
        </div>
        <div class="buttons">
          <a
            v-if="address"
            class="link-button"
            :href="address"
            target="_blank"
            rel="noopener"
          >Abrir</a>
          <BaseButton
            class="copy-button"
            variant="quiet"
            @click="store.copyAddress()"
          >
            <IconCopy
              :size="18"
              stroke-width="2"
              aria-hidden="true"
            />
            Copiar
          </BaseButton>
          <BaseButton
            v-if="storefront.published"
            class="offline-button"
            variant="quiet"
            :disabled="busy"
            @click="asking = 'unpublish'"
          >
            <IconWorldOff
              :size="18"
              stroke-width="2"
              aria-hidden="true"
            />
            Tirar do ar
          </BaseButton>
          <BaseButton
            v-else
            class="publish-button"
            variant="primary"
            :disabled="busy"
            @click="asking = 'publish'"
          >
            Publicar
          </BaseButton>
          <BaseButton
            class="preview-button"
            @click="previewOpen = true"
          >
            Ver prévia
          </BaseButton>
        </div>
        <p
          v-if="copied !== null"
          role="status"
          class="muted"
        >
          {{ copied ? 'Endereço copiado.' : 'Não foi possível copiar. Selecione o endereço e copie.' }}
        </p>
      </header>

      <p
        v-if="notice"
        role="status"
        class="notice"
      >
        {{ notice }}
      </p>
      <div
        v-if="error"
        class="alert"
        role="alert"
      >
        <p>{{ error }}</p>
        <BaseButton
          v-if="conflict"
          @click="store.reload()"
        >
          Recarregar
        </BaseButton>
        <RouterLink
          v-if="nothingPublished"
          :to="{ name: 'catalog' }"
          class="link-button"
        >
          Ir para Catálogo
        </RouterLink>
      </div>

      <div class="layout">
        <div class="form">
          <CatalogTabs
            v-model="tab"
            :tabs="portalTabs"
            label="Seções da página da loja"
          />
          <div
            :id="`panel-${tab}`"
            role="tabpanel"
            :aria-labelledby="`tab-${tab}`"
          >
            <TemplateTab
              v-if="tab === 'modelo'"
              :templates="templates"
              :current-key="storefront.template.key"
              :busy="busy"
              :suggested="suggested"
              :can-settings="canSettings"
              @use="store.useTemplate($event)"
            />
            <LookTab
              v-else-if="tab === 'aparencia'"
              v-model:colour="draft.colour"
              :storefront="storefront"
              :uploading="uploading"
              :photo-error="photoError"
              :busy="busy"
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
        </div>

        <aside class="side">
          <PortalPreview
            v-if="previewData"
            :page="previewData.page"
            :catalog="previewData.catalog"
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
.head {
  display: flex;
  flex-direction: column;
  gap: 8px;
  width: 100%;
}
.address {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 8px 12px;
}
.state {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  padding: 2px 6px;
  border-radius: var(--enc-radius-badge);
  font-weight: 600;
}
.state--on {
  background: var(--enc-status-ready-fill);
  color: var(--enc-status-ready-text);
}
.state--off {
  background: var(--enc-status-neutral-fill);
  color: var(--enc-status-neutral-text);
  border: 1px solid var(--enc-hairline);
}
.buttons {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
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
.layout {
  display: grid;
  grid-template-columns: minmax(0, 1fr) auto;
  gap: 24px;
  align-items: start;
  width: 100%;
}
.form {
  display: flex;
  flex-direction: column;
  gap: 16px;
  min-width: 0;
}
.side {
  position: sticky;
  top: 16px;
}
/*
 * Weight by position too: "Publicar" (when shown) first, then "Ver prévia",
 * "Abrir" and "Copiar", and "Tirar do ar", the one that takes the store
 * offline, last and apart. CSS `order` only: the DOM (and so the keyboard)
 * order stays as it was.
 */
.publish-button {
  order: 0;
}
.preview-button {
  display: none;
  order: 1;
}
.link-button {
  order: 2;
}
.copy-button {
  order: 3;
}
.offline-button {
  order: 4;
}
.sheet {
  display: flex;
  flex-direction: column;
  gap: 16px;
}

/*
 * Below 900 px the preview no longer fits beside the form (a 390 px frame and
 * its border): it moves behind "Ver prévia", as on the phone. This is the one
 * screen with a second breakpoint, for a tablet or a narrow window.
 */
@media (max-width: 900px) {
  .layout {
    grid-template-columns: minmax(0, 1fr);
  }
  .side {
    display: none;
  }
  .preview-button {
    display: inline-block;
  }
}

/* Phone: every action is a full-width row. */
@media (max-width: 640px) {
  .portal {
    align-items: stretch;
  }
  .buttons {
    flex-direction: column;
  }
  .link-button {
    justify-content: center;
  }
  /* A quiet button keeps the control height but not the full width; it lines up with the text above it. */
  .copy-button,
  .offline-button {
    align-self: flex-start;
    margin-left: -15px;
  }
}
</style>
