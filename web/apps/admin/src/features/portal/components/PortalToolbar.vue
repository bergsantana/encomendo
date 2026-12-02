<script setup lang="ts">
/**
 * PortalToolbar is the bar over the Página da loja workspace: the store's
 * address with "Abrir" and "Copiar", whether the page is "No ar" or "Em
 * preparação", the style in use ("Estilo da página: Custom"), the device of
 * the preview ("Computador" / "Celular"), the save state, "Importar estilo" and
 * "Exportar estilo" (the style file, ADR 0037 section 10), and "Publicar" or
 * "Tirar do ar". The save state and the live state are separate indicators: an
 * unsaved field never makes a live store a draft (ADR 0036). It only shows
 * and asks; the view decides what each ask does.
 *
 * The device group is drawn only where a desktop page fits beside the form
 * (1360 px and up, `desktopAvailable`); anywhere narrower the preview is a
 * phone and there is nothing to choose. "Ver prévia" opens the preview as a
 * full-screen sheet and shows only below 901 px. On a phone the actions are
 * short rows (Publicar and Ver prévia, then Abrir and Copiar, then Importar estilo and Exportar estilo) so the form
 * starts on the first screen.
 */
import { BaseButton, IconCheck, IconCopy, IconExternalLink, IconWorldOff, IconX, PageToolbar } from '@encomendo/ui'
import { computed } from 'vue'

import type { SaveState } from '../store'

/** Device is the preview's frame: a 390 px phone or a 1280 px desktop page. */
export type Device = 'phone' | 'desktop'

const props = defineProps<{
  /** desktopAvailable is whether the viewport has room for the "Computador" frame; without it the group is not drawn. */
  desktopAvailable: boolean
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
}>()

const device = defineModel<Device>('device', { required: true })

const emit = defineEmits<{
  copy: []
  reload: []
  publish: []
  unpublish: []
  preview: []
  importStyle: []
  exportStyle: []
}>()

const devices: readonly { id: Device; label: string }[] = [
  { id: 'desktop', label: 'Computador' },
  { id: 'phone', label: 'Celular' },
]

const saveText = computed(() => {
  if (props.saveState === 'dirty') return 'Alterações não salvas'
  if (props.saveState === 'saving') return 'Salvando…'
  if (props.saveState === 'saved') return 'Página da loja salva.'
  return ''
})
</script>

<template>
  <div class="toolbar">
    <PageToolbar label="Barra da página da loja">
      <div class="identity">
        <strong class="enc-code">{{ host }}</strong>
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
        <span class="style">Estilo da página: {{ styleName }}</span>
      </div>
      <div
        v-if="desktopAvailable"
        class="devices"
        role="group"
        aria-label="Tamanho da prévia"
      >
        <BaseButton
          v-for="option in devices"
          :key="option.id"
          class="device"
          :class="{ 'device--on': device === option.id }"
          :aria-pressed="device === option.id"
          @click="device = option.id"
        >
          {{ option.label }}
        </BaseButton>
      </div>
      <template #end>
        <div
          class="buttons"
          :class="{ 'buttons--live': published }"
        >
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
            class="import-button"
            @click="emit('importStyle')"
          >
            Importar estilo
          </BaseButton>
          <BaseButton
            class="export-button"
            @click="emit('exportStyle')"
          >
            Exportar estilo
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
          <BaseButton
            class="preview-button"
            @click="emit('preview')"
          >
            Ver prévia
          </BaseButton>
        </div>
      </template>
    </PageToolbar>

    <div class="messages">
      <!-- Always in the page, empty when there is nothing to say, so a screen reader hears the text when it appears. -->
      <p
        role="status"
        class="save-state"
        :class="`save-state--${saveState}`"
      >
        {{ saveText }}
      </p>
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
  gap: 8px;
  width: 100%;
}
p {
  margin: 0;
}
.muted {
  color: var(--enc-ink-secondary);
}
.identity {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 8px 12px;
  min-height: var(--enc-control-height, 32px);
}
.style {
  color: var(--enc-ink-secondary);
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
.devices {
  display: inline-flex;
  gap: 4px;
}
/* The one pressed device is marked by its border and weight, not a colour: graphite stays for the one primary action. */
.device--on {
  border-color: var(--enc-ink);
  background: var(--enc-ground);
  box-shadow: inset 0 -3px 0 var(--enc-accent);
}
.buttons {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
}
.link-button {
  display: inline-flex;
  align-items: center;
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
  /* The row keeps its height when empty, so the workspace below does not jump as the first edit appears. */
  min-height: 22px;
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 4px 12px;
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
.conflict {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 8px 12px;
  color: var(--enc-status-alert-text);
  font-weight: 600;
}
/*
 * Weight by position too: "Publicar" (when shown) first, then "Ver prévia",
 * "Abrir" and "Copiar", "Importar estilo" and "Exportar estilo", and "Tirar
 * do ar", the one that takes the store offline, last and apart. CSS `order` only: the DOM (and so the keyboard)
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
.import-button {
  order: 4;
}
.export-button {
  order: 5;
}
.offline-button {
  order: 6;
}

/* Below 901 px the preview is behind "Ver prévia", always a phone. This is the one screen with a second breakpoint (a tablet or a narrow window). */
@media (max-width: 900px) {
  .preview-button {
    display: inline-flex;
  }
}

/*
 * Phone: two columns. "Publicar" and "Ver prévia" share the first row; "Abrir"
 * and "Copiar" share the second, both quiet (no border), so the form starts on
 * the first screen. Once the page is live "Ver prévia" takes the first row
 * alone and "Tirar do ar" the last, left-aligned like the text above it.
 */
@media (max-width: 640px) {
  /* On a phone the page is already long: no reserved row. */
  .messages {
    min-height: 0;
  }
  .buttons {
    display: grid;
    grid-template-columns: 1fr 1fr;
    gap: 8px;
    width: 100%;
  }
  .buttons > * {
    justify-content: center;
    min-width: 0;
  }
  .link-button {
    border-color: transparent;
    background: transparent;
  }
  .buttons--live .preview-button {
    grid-column: 1 / -1;
  }
  .offline-button {
    grid-column: 1 / -1;
    justify-self: start;
    margin-left: -15px;
  }
}
</style>
