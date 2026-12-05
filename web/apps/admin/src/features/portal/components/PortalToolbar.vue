<script setup lang="ts">
/**
 * PortalToolbar is the head of the Página da loja workspace: the title with
 * the state badge ("No ar" or "Em preparação"), the store's address and the
 * style in use under it ("Estilo da página: Custom") beside the save state,
 * and one group of actions: "Abrir" and "Copiar" for the address, "Ver prévia"
 * and "Publicar" or "Tirar do ar". The publication state and the save state
 * are separate facts: an unsaved field never makes a live store a draft
 * (ADR 0036). A live page whose store has no approved Asaas account says it
 * does not take orders yet, with "Ir para Pagamento" for the Dono (ADR 0048).
 * It only shows and asks; the view decides what each ask does.
 *
 * "Ver prévia" opens the preview as a full-screen sheet and shows only below
 * 901 px, where the preview no longer fits beside the form. "Computador" and
 * "Celular" are not here: they sit with the preview they change
 * (`DeviceSwitch`). "Importar estilo" and "Exportar estilo" sit with the
 * appearance controls (`IdentityTab`), not in this bar.
 */
import { BaseButton, IconCheck, IconCopy, IconExternalLink, IconWorldOff, IconX, PageHeader } from '@encomendo/ui'
import { computed } from 'vue'
import { RouterLink } from 'vue-router'

import type { SaveState } from '../store'

const props = withDefaults(defineProps<{
  /** host is the store's address without the scheme, such as "altarpm.encomendo.com.br". */
  host: string
  /** address is the store page's safe `https` link, or undefined when there is none to open. */
  address: string | undefined
  published: boolean
  /** styleName is the name of the page style in use; "Padrão" when none. */
  styleName: string
  saveState: SaveState
  /** conflict is the sentence of a refused save over someone else's change; "Recarregar" goes with it. */
  conflict: string | null
  /** copied is the answer of "Copiar": true, false (the browser refused) or null. */
  copied: boolean | null
  busy: boolean
  /** takesOrders is false when the store has no approved Asaas account (`Storefront.onlinePaymentApproved`), so its page takes no orders (ADR 0048). */
  takesOrders?: boolean
  /** canOpenPayment offers "Ir para Pagamento", which only the Dono may open. */
  canOpenPayment?: boolean
}>(), { takesOrders: true, canOpenPayment: false })

const emit = defineEmits<{
  copy: []
  reload: []
  publish: []
  unpublish: []
  preview: []
}>()

const saveText = computed(() => {
  if (props.saveState === 'dirty') return 'Alterações não salvas'
  if (props.saveState === 'saving') return 'Salvando…'
  if (props.saveState === 'saved') return 'Página da loja salva.'
  return ''
})
</script>

<template>
  <div class="toolbar">
    <PageHeader title="Página da loja">
      <template #status>
        <span
          class="state"
          :class="published ? 'state--on' : 'state--off'"
        >
          <IconCheck
            v-if="published"
            :size="14"
            aria-hidden="true"
          />
          <IconX
            v-else
            :size="14"
            aria-hidden="true"
          />
          {{ published ? 'No ar' : 'Em preparação' }}
        </span>
      </template>
      <div class="facts">
        <strong class="enc-code">{{ host }}</strong>
        <span aria-hidden="true">·</span>
        <span>Estilo da página: {{ styleName }}</span>
        <!-- Always in the page, empty when there is nothing to say, so a screen reader hears the text when it appears. -->
        <span
          role="status"
          class="save-state"
          :class="`save-state--${saveState}`"
        >{{ saveText }}</span>
      </div>
      <template #actions>
        <a
          v-if="address"
          class="link-button"
          :href="address"
          target="_blank"
          rel="noopener"
        >
          <IconExternalLink
            :size="18"
            stroke-width="2"
            aria-hidden="true"
          />
          Abrir
        </a>
        <BaseButton
          class="copy-button"
          variant="quiet"
          @click="emit('copy')"
        >
          <IconCopy
            :size="18"
            stroke-width="2"
            aria-hidden="true"
          />
          Copiar
        </BaseButton>
        <BaseButton
          class="preview-button"
          @click="emit('preview')"
        >
          Ver prévia
        </BaseButton>
        <BaseButton
          v-if="published"
          class="offline-button"
          variant="quiet"
          :disabled="busy"
          @click="emit('unpublish')"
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
          @click="emit('publish')"
        >
          Publicar
        </BaseButton>
      </template>
    </PageHeader>

    <p
      v-if="published && !takesOrders"
      class="not-taking"
    >
      A página está no ar, mas ainda não recebe pedidos: a conta do Asaas não está aprovada.
      <RouterLink
        v-if="canOpenPayment"
        :to="{ name: 'settings', hash: '#pagamento' }"
      >Ir para Pagamento</RouterLink>
    </p>

    <div
      v-if="conflict !== null || copied !== null"
      class="messages"
    >
      <p
        v-if="conflict !== null"
        role="alert"
        class="conflict"
      >
        {{ conflict }}
        <BaseButton @click="emit('reload')">
          Recarregar
        </BaseButton>
      </p>
      <p
        v-if="copied !== null"
        role="status"
        class="muted"
      >
        {{ copied ? 'Endereço copiado.' : 'Não foi possível copiar. Selecione o endereço e copie.' }}
      </p>
    </div>
  </div>
</template>

<style scoped>
.toolbar {
  display: flex;
  flex-direction: column;
  gap: var(--enc-space-2);
  width: 100%;
}
p {
  margin: 0;
}
.muted {
  color: var(--enc-ink-secondary);
}
.facts {
  display: flex;
  flex-wrap: wrap;
  align-items: baseline;
  gap: 2px 8px;
  overflow-wrap: anywhere;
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
.not-taking {
  color: var(--enc-ink-secondary);
}
.save-state {
  font-weight: 600;
}
.save-state--dirty {
  color: var(--enc-ink);
}
.save-state--saved {
  color: var(--enc-status-ready-text);
}
.link-button {
  box-sizing: border-box;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  gap: 8px;
  height: var(--enc-control-height, 32px);
  padding: 0 14px;
  border: 1px solid var(--enc-secondary-border);
  border-radius: var(--enc-radius-card);
  background: var(--enc-surface);
  color: var(--enc-ink);
  font-weight: 600;
  text-decoration: none;
}
.messages {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 4px 12px;
}
.conflict {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 8px 12px;
  color: var(--enc-status-alert-text);
  font-weight: 600;
}

/* Below 901 px the preview is behind "Ver prévia", always a phone. This is the one screen with a second breakpoint (a tablet or a narrow window). */
.preview-button {
  display: none;
}
@media (max-width: 900px) {
  .preview-button {
    display: inline-flex;
  }
}

/*
 * Phone: the four actions are two short rows of two, in reading order ("Abrir"
 * and "Copiar", then "Ver prévia" and "Publicar" or "Tirar do ar"), so the
 * form starts on the first screen.
 */
@media (max-width: 640px) {
  /* The link is a thumb target on a phone: as tall as a control, text centred. */
  .not-taking a {
    display: inline-flex;
    align-items: center;
    min-height: var(--enc-control-height);
  }
  /* The address and the style wrap onto their own lines: a separator left at a line's end would dangle. */
  .facts > [aria-hidden='true'] {
    display: none;
  }
  .toolbar :deep(.enc-page-header__actions) {
    display: grid;
    grid-template-columns: 1fr 1fr;
  }
  .toolbar :deep(.enc-page-header__actions) > * {
    min-width: 0;
  }
}
</style>
