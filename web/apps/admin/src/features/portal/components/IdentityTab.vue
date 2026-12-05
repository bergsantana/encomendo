<script setup lang="ts">
/**
 * IdentityTab is "Identidade e cores", in this order: "Estilo da página" with
 * its "Arquivo de estilo" ("Importar estilo" and "Exportar estilo", ADR 0037
 * section 10, here because the file is the look's own and the page bar is for
 * the address and publication), "Logo", "Cor da loja" as named swatches, and "Cores da loja" (ADR 0037).
 * The logo changes on the server at once; the style, the colour and the
 * colours are saved together with "Salvar". The swatch names and values are
 * the storefront package's, so the preview and the store page paint the same
 * colour. Colour never stands alone: the chosen swatch carries a check and
 * its name. "Cor da loja" is what "Automática" colours the page with.
 */
import type { PaletteColour, PortalPhotoSlot, Storefront, TemplatePresentation } from '@encomendo/api'
import { paletteColours, paletteHex, paletteNames } from '@encomendo/storefront'
import { BaseButton, IconCheck } from '@encomendo/ui'
import { nextTick, useTemplateRef } from 'vue'

import type { Issues, ThemeDraft } from '../form'
import PhotoSlot from './PhotoSlot.vue'
import StyleCards from './StyleCards.vue'
import ThemeColours from './ThemeColours.vue'

defineProps<{
  storefront: Storefront
  /** uploading is the slot being sent or removed; every photo control waits while one is. */
  uploading: PortalPhotoSlot | null
  photoError: string | null
  busy: boolean
  /** presentations are the styles of the Modelo in use, Padrão not included. */
  presentations: readonly TemplatePresentation[]
  issues: Issues
}>()

const colour = defineModel<PaletteColour>('colour', { required: true })
const presentationKey = defineModel<string>('presentationKey', { required: true })
const theme = defineModel<ThemeDraft>('theme', { required: true })

const emit = defineEmits<{
  upload: [slot: PortalPhotoSlot, file: File]
  remove: [slot: PortalPhotoSlot]
  save: []
  importStyle: []
  exportStyle: []
}>()

const colours = useTemplateRef<HTMLFieldSetElement>('colours')

/**
 * focusColour moves focus to the colour now in use after "Usar {cor}" in
 * "Estilo da página": that button leaves the page once the colour is applied,
 * and focus would fall to the body. It waits a tick for the radio to be checked.
 */
async function focusColour(): Promise<void> {
  await nextTick()
  colours.value?.querySelector<HTMLInputElement>('input[type=radio]:checked')?.focus()
}
</script>

<template>
  <form
    class="tab"
    aria-label="Identidade e cores"
    novalidate
    @submit.prevent="emit('save')"
  >
    <p
      v-if="photoError"
      role="alert"
      class="error"
    >
      {{ photoError }}
    </p>
    <StyleCards
      v-model:presentation-key="presentationKey"
      v-model:colour="colour"
      :presentations="presentations"
      :in-use="storefront.presentationKey ?? ''"
      :error="issues.presentationKey ?? null"
      @colour-applied="focusColour"
    />

    <fieldset class="style-file">
      <legend>Arquivo de estilo</legend>
      <p class="hint">
        Exporte o estilo do formulário para guardar ou levar a outra loja. Importe um arquivo para preencher o formulário.
      </p>
      <BaseButton @click="emit('importStyle')">
        Importar estilo
      </BaseButton>
      <BaseButton @click="emit('exportStyle')">
        Exportar estilo
      </BaseButton>
    </fieldset>

    <PhotoSlot
      photo="logo"
      legend="Logo"
      hint="Quadrada, com pelo menos 256 px. JPEG, PNG ou WebP até 5 MB."
      :url="storefront.logo?.url"
      :uploading="uploading"
      @upload="(slot, file) => emit('upload', slot, file)"
      @remove="emit('remove', $event)"
    />

    <fieldset
      ref="colours"
      class="colours"
    >
      <legend>Cor da loja</legend>
      <p class="hint">
        Vale quando as Cores da loja estão em Automática.
      </p>
      <label
        v-for="key in paletteColours"
        :key="key"
        class="swatch enc-check"
        :class="{ 'swatch--chosen': colour === key }"
      >
        <input
          v-model="colour"
          type="radio"
          name="colour"
          :value="key"
        >
        <span
          class="swatch__chip"
          :style="{ background: paletteHex[key] }"
          aria-hidden="true"
        >
          <IconCheck
            v-if="colour === key"
            :size="16"
            aria-hidden="true"
          />
        </span>
        {{ paletteNames[key] }}
      </label>
    </fieldset>

    <ThemeColours
      v-model="theme"
      :issues="issues"
    />

    <div class="actions enc-sheet-actions">
      <BaseButton
        type="submit"
        :disabled="busy"
      >
        Salvar
      </BaseButton>
    </div>
  </form>
</template>

<style scoped>
.tab {
  display: flex;
  flex-direction: column;
  gap: var(--enc-space-4);
  min-width: 0;
}
p {
  margin: 0;
}
.hint {
  flex-basis: 100%;
  color: var(--enc-ink-secondary);
}
.error {
  color: var(--enc-status-alert-text);
  font-weight: 600;
}
fieldset {
  min-width: 0;
  margin: 0;
  padding: var(--enc-space-3);
  border: 1px solid var(--enc-hairline);
  border-radius: var(--enc-radius-card);
}
legend {
  padding: 0 4px;
  font-weight: 600;
}
.style-file {
  display: flex;
  flex-flow: row wrap;
  gap: var(--enc-space-2);
}
.colours {
  display: flex;
  flex-flow: row wrap;
  gap: var(--enc-space-2) var(--enc-space-4);
}
.swatch {
  align-items: center;
}
.swatch__chip {
  display: inline-grid;
  place-items: center;
  width: 24px;
  height: 24px;
  border: 1px solid var(--enc-hairline);
  border-radius: var(--enc-radius-badge);
  color: #fff;
}
.swatch--chosen {
  font-weight: 600;
}
.actions {
  display: flex;
  gap: var(--enc-space-2);
}
</style>
