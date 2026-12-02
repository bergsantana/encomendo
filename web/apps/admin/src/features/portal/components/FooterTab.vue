<script setup lang="ts">
/**
 * FooterTab is "Rodapé" (ADR 0037): "Mostrar o rodapé" and one block per part
 * with its own switch: the logo or the name, "Sobre nós", "Contato", "Redes
 * sociais" and "Imagem do rodapé". The store's WhatsApp and its pickup
 * address are read from Configurações and Informações and shown here with
 * where to change them, so nothing is typed twice. "Faixa acima do
 * rodapé" has a title and a text over the photo, and "Destaque do rodapé" is
 * a band under it with a title, a text and a note; it needs no photo. Empty parts are never
 * drawn on the page. The photo changes on the server at once; the rest is
 * saved with "Salvar". Social links are `https` addresses of their own
 * network, one per network, up to six.
 */
import type { PortalPhotoSlot, SocialNetwork, Storefront } from '@encomendo/api'
import { socialNetworks } from '@encomendo/storefront'
import { BaseButton, BaseInput, BaseSelect, IconPlus } from '@encomendo/ui'
import { computed, ref, useId } from 'vue'
import { RouterLink } from 'vue-router'

import { type FooterDraft, type Issues, maxSocial, type PortalTab } from '../form'
import { useListRows } from '../useListRows'
import FocalPointPicker from './FocalPointPicker.vue'
import PhotoSlot from './PhotoSlot.vue'
import RowActions from './RowActions.vue'

const props = defineProps<{
  storefront: Storefront
  uploading: PortalPhotoSlot | null
  photoError: string | null
  issues: Issues
  busy: boolean
  /** whatsapp is the number of Configurações as people write it, or null when none is set. */
  whatsapp: string | null
  /** address is the pickup address of "Informações" as typed. */
  address: string
  /** canChangeWhatsapp shows the link to Configurações, which only the owner opens. */
  canChangeWhatsapp: boolean
}>()

const model = defineModel<FooterDraft>({ required: true })

const emit = defineEmits<{
  upload: [slot: PortalPhotoSlot, file: File]
  remove: [slot: PortalPhotoSlot]
  /** goto asks the screen to open another group ("Alterar em Informações"). */
  goto: [group: PortalTab]
  save: []
}>()

// Bound from script: a static attribute holding `//` breaks vue-tsc's template scope analysis.
const httpsPlaceholder = 'https://'
const prefix = useId()
const root = ref<HTMLElement | null>(null)
const rows = useListRows(root, () => model.value.social.length)
const networkOptions = socialNetworks.map((entry) => ({ value: entry.network, label: entry.label }))
const full = computed(() => model.value.social.length >= maxSocial)
const unused = computed(() => socialNetworks.find((entry) => !model.value.social.some((link) => link.network === entry.network)))
const photo = computed(() => props.storefront.footerImage)

function set(patch: Partial<FooterDraft>): void {
  model.value = { ...model.value, ...patch }
}

function check(key: 'visible' | 'showBrand' | 'showAbout' | 'showContact' | 'showSocial' | 'showImage' | 'showHighlight', event: Event): void {
  if (event.target instanceof HTMLInputElement) set({ [key]: event.target.checked })
}

function setLink(index: number, patch: Partial<FooterDraft['social'][number]>): void {
  set({ social: model.value.social.map((link, position) => (position === index ? { ...link, ...patch } : link)) })
}

const isNetwork = (value: string): value is SocialNetwork => socialNetworks.some((entry) => entry.network === value)

function pickNetwork(index: number, value: string): void {
  if (isNetwork(value)) setLink(index, { network: value })
}

function addNetwork(): void {
  const next = unused.value
  if (next === undefined) return
  set({ social: [...model.value.social, { network: next.network, url: '' }] })
  void rows.added()
}

function removeNetwork(index: number): void {
  set({ social: model.value.social.filter((_, position) => position !== index) })
  void rows.removed(index)
}

function slide(event: Event): void {
  if (event.target instanceof HTMLInputElement) set({ imageShade: Number(event.target.value) })
}
</script>

<template>
  <form
    ref="root"
    class="tab"
    aria-label="Rodapé"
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
    <label class="enc-check">
      <input
        type="checkbox"
        :checked="model.visible"
        @change="check('visible', $event)"
      >
      Mostrar o rodapé
    </label>
    <p class="hint">
      Partes vazias não aparecem na loja.
    </p>

    <fieldset>
      <legend>Logo ou nome</legend>
      <label class="enc-check">
        <input
          type="checkbox"
          :checked="model.showBrand"
          @change="check('showBrand', $event)"
        >
        Mostrar logo ou nome
      </label>
    </fieldset>

    <fieldset>
      <legend>Sobre nós</legend>
      <label class="enc-check">
        <input
          type="checkbox"
          :checked="model.showAbout"
          @change="check('showAbout', $event)"
        >
        Mostrar sobre nós
      </label>
      <div class="field">
        <label
          class="field__label"
          :for="`${prefix}-about`"
        >Texto do sobre nós</label>
        <textarea
          :id="`${prefix}-about`"
          rows="4"
          :value="model.about"
          :aria-invalid="issues['footer.about'] ? 'true' : undefined"
          :aria-describedby="`${prefix}-about-hint${issues['footer.about'] ? ` ${prefix}-about-error` : ''}`"
          @input="set({ about: ($event.target as HTMLTextAreaElement).value })"
        />
        <p
          v-if="issues['footer.about']"
          :id="`${prefix}-about-error`"
          class="error"
        >
          {{ issues['footer.about'] }}
        </p>
        <p
          :id="`${prefix}-about-hint`"
          class="hint"
        >
          Até 300 caracteres. As quebras de linha ficam.
        </p>
      </div>
    </fieldset>

    <fieldset>
      <legend>Contato</legend>
      <label class="enc-check">
        <input
          type="checkbox"
          :checked="model.showContact"
          @change="check('showContact', $event)"
        >
        Mostrar contato
      </label>
      <BaseInput
        :model-value="model.email"
        label="E-mail"
        type="email"
        :error="issues['footer.email'] ?? null"
        @update:model-value="set({ email: $event })"
      />
      <BaseInput
        :model-value="model.phone"
        label="Telefone"
        hint="Com DDD."
        inputmode="tel"
        :error="issues['footer.phone'] ?? null"
        @update:model-value="set({ phone: $event })"
      />
      <div class="read-only">
        <p class="label">
          WhatsApp da loja
        </p>
        <p>{{ whatsapp ?? 'Não informado' }}</p>
        <RouterLink
          v-if="canChangeWhatsapp"
          :to="{ name: 'settings' }"
        >
          Alterar em Configurações
        </RouterLink>
      </div>
      <div class="read-only">
        <p class="label">
          Endereço para retirada
        </p>
        <p>{{ address.trim() === '' ? 'Não informado' : address }}</p>
        <BaseButton
          variant="quiet"
          @click="emit('goto', 'informacoes')"
        >
          Alterar em Informações
        </BaseButton>
      </div>
    </fieldset>

    <fieldset>
      <legend>Redes sociais</legend>
      <label class="enc-check">
        <input
          type="checkbox"
          :checked="model.showSocial"
          @change="check('showSocial', $event)"
        >
        Mostrar redes sociais
      </label>
      <p class="hint">
        Até 6 redes, uma de cada. Só endereços https://.
      </p>
      <p
        v-if="issues['footer.social']"
        role="alert"
        class="error"
      >
        {{ issues['footer.social'] }}
      </p>
      <fieldset
        v-for="(link, index) in model.social"
        :key="rows.ids.value[index] ?? index"
        :data-row-id="rows.ids.value[index]"
        class="network"
      >
        <legend>{{ `Rede ${index + 1}` }}</legend>
        <BaseSelect
          :model-value="link.network"
          label="Rede"
          :options="networkOptions"
          :error="issues[`footer.social[${index}].network`] ?? null"
          @update:model-value="pickNetwork(index, $event)"
        />
        <BaseInput
          :model-value="link.url"
          label="Endereço da rede"
          :placeholder="httpsPlaceholder"
          inputmode="url"
          :error="issues[`footer.social[${index}].url`] ?? null"
          @update:model-value="setLink(index, { url: $event })"
        />
        <RowActions
          noun="rede"
          :index="index"
          :count="model.social.length"
          :movable="false"
          @remove="removeNetwork(index)"
        />
      </fieldset>
      <BaseButton
        data-list-add
        :disabled="full || unused === undefined"
        @click="addNetwork"
      >
        <IconPlus
          :size="16"
          aria-hidden="true"
        />
        Adicionar rede
      </BaseButton>
      <p
        v-if="full"
        class="hint"
      >
        Use até 6 redes.
      </p>
    </fieldset>

    <PhotoSlot
      photo="footer"
      legend="Imagem do rodapé"
      hint="Larga, com pelo menos 1200 × 400 px. JPEG, PNG ou WebP até 5 MB."
      :url="photo?.url"
      :uploading="uploading"
      @upload="(slot, file) => emit('upload', slot, file)"
      @remove="emit('remove', $event)"
    />
    <fieldset v-if="photo">
      <legend>Como usar a imagem</legend>
      <label class="enc-check">
        <input
          type="checkbox"
          :checked="model.showImage"
          @change="check('showImage', $event)"
        >
        Mostrar imagem do rodapé
      </label>
      <label class="enc-check">
        <input
          type="radio"
          :name="`${prefix}-mode`"
          value="banner"
          :checked="model.imageMode === 'banner'"
          @change="set({ imageMode: 'banner' })"
        >
        Faixa acima do rodapé
      </label>
      <label class="enc-check">
        <input
          type="radio"
          :name="`${prefix}-mode`"
          value="background"
          :checked="model.imageMode === 'background'"
          @change="set({ imageMode: 'background' })"
        >
        Fundo do rodapé
      </label>
      <div
        v-if="model.imageMode === 'background'"
        class="field"
      >
        <label
          class="field__label"
          :for="`${prefix}-shade`"
        >Escurecer a foto</label>
        <div class="shade">
          <input
            :id="`${prefix}-shade`"
            type="range"
            min="30"
            max="80"
            step="5"
            :value="model.imageShade"
            :aria-describedby="`${prefix}-shade-value`"
            @input="slide"
          >
          <output
            :id="`${prefix}-shade-value`"
            class="shade__value"
          >{{ model.imageShade }}%</output>
        </div>
        <p
          v-if="issues['footer.imageShade']"
          class="error"
        >
          {{ issues['footer.imageShade'] }}
        </p>
      </div>
      <template v-if="model.imageMode === 'banner'">
        <BaseInput
          :model-value="model.bannerTitle"
          label="Título sobre a foto"
          hint="Até 80 caracteres, em uma linha."
          :error="issues['footer.bannerTitle'] ?? null"
          @update:model-value="set({ bannerTitle: $event })"
        />
        <div class="field">
          <label
            class="field__label"
            :for="`${prefix}-banner-text`"
          >Texto sobre a foto</label>
          <textarea
            :id="`${prefix}-banner-text`"
            rows="3"
            :value="model.bannerText"
            :aria-invalid="issues['footer.bannerText'] ? 'true' : undefined"
            :aria-describedby="`${prefix}-banner-text-hint${issues['footer.bannerText'] ? ` ${prefix}-banner-text-error` : ''}`"
            @input="set({ bannerText: ($event.target as HTMLTextAreaElement).value })"
          />
          <p
            v-if="issues['footer.bannerText']"
            :id="`${prefix}-banner-text-error`"
            class="error"
          >
            {{ issues['footer.bannerText'] }}
          </p>
          <p
            :id="`${prefix}-banner-text-hint`"
            class="hint"
          >
            Até 240 caracteres. As quebras de linha ficam. Fica sobre uma parte escurecida da foto.
          </p>
        </div>
      </template>
      <FocalPointPicker
        :model-value="model.imageFocal"
        :src="photo.url"
        legend="Enquadramento da imagem do rodapé"
        :error="issues['footer.imageFocalPoint'] ?? null"
        @update:model-value="set({ imageFocal: $event })"
      />
    </fieldset>

    <fieldset>
      <legend>Destaque do rodapé</legend>
      <label class="enc-check">
        <input
          type="checkbox"
          :checked="model.showHighlight"
          @change="check('showHighlight', $event)"
        >
        Mostrar destaque
      </label>
      <p class="hint">
        Uma faixa abaixo da foto. Não precisa de foto. Sem título e sem texto, ela não aparece.
      </p>
      <BaseInput
        :model-value="model.highlightTitle"
        label="Título do destaque"
        hint="Até 40 caracteres."
        :error="issues['footer.highlightTitle'] ?? null"
        @update:model-value="set({ highlightTitle: $event })"
      />
      <BaseInput
        :model-value="model.highlightText"
        label="Texto do destaque"
        hint="Até 160 caracteres."
        :error="issues['footer.highlightText'] ?? null"
        @update:model-value="set({ highlightText: $event })"
      />
      <BaseInput
        :model-value="model.highlightNote"
        label="Observação"
        hint="Até 200 caracteres. Aparece pequena, abaixo do destaque."
        :error="issues['footer.highlightNote'] ?? null"
        @update:model-value="set({ highlightNote: $event })"
      />
    </fieldset>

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
  max-width: 560px;
}
p {
  margin: 0;
}
.hint {
  color: var(--enc-ink-secondary);
}
.error {
  color: var(--enc-status-alert-text);
  font-weight: 600;
}
.label {
  font-weight: 600;
}
fieldset {
  display: flex;
  flex-direction: column;
  align-items: flex-start;
  gap: var(--enc-space-3);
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
fieldset :deep(.enc-field),
.field,
.network {
  align-self: stretch;
}
.field {
  display: flex;
  flex-direction: column;
  gap: var(--enc-space-1);
}
.field__label {
  font-weight: 600;
}
textarea {
  padding: 6px 10px;
  border: 1px solid var(--enc-secondary-border);
  border-radius: var(--enc-radius-card);
  background: var(--enc-surface);
  color: var(--enc-ink);
  font: inherit;
}
.read-only {
  display: flex;
  flex-direction: column;
  align-items: flex-start;
  gap: var(--enc-space-1);
}
.shade {
  display: flex;
  align-items: center;
  gap: var(--enc-space-3);
}
.shade input {
  flex: 1;
  min-width: 0;
  min-height: var(--enc-control-height, 32px);
}
.shade__value {
  min-width: 5ch;
  font-variant-numeric: tabular-nums;
}
.actions {
  display: flex;
  gap: var(--enc-space-2);
}

@media (max-width: 640px) {
  fieldset > .enc-button,
  .network > :deep(.row-actions) {
    align-self: stretch;
  }
}
</style>
