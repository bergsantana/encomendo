<script setup lang="ts">
/**
 * ThemeColours is "Cores da loja" (ADR 0037): the card "Automática" (today's
 * colours, from the style and "Cor da loja") and one card per ready-made
 * combination, each with four swatches and the word "Claro" or "Escuro", then
 * "Personalizar cores" (closed by default) with the thirteen roles. A pair
 * below WCAG AA is named with an icon and words, under the cards where it is
 * seen even with the details closed, with "Ajustar contraste", and again under
 * the colour that breaks it. When "Ajustar contraste" cannot fix a pair, it
 * says the backgrounds are the problem. Picking a
 * combination copies its colours into the draft; the store keeps the colours,
 * so a change of the combinations in code never repaints a store.
 */
import { adjustContrast, contrastIssues, themePresets, themeRoles, withColour } from '@encomendo/storefront'
import type { ThemeRole } from '@encomendo/storefront'
import { BaseButton, IconAlertTriangle, IconCheck } from '@encomendo/ui'
import { computed, ref, useId } from 'vue'

import { type Issues, sameValue, type ThemeDraft } from '../form'
import ColourField from './ColourField.vue'

const props = defineProps<{
  /** issues are the server's refusals; a contrast message only the server knew is listed too. */
  issues: Issues
}>()

const theme = defineModel<ThemeDraft>({ required: true })

const prefix = useId()
/** adjustFailed says "Ajustar contraste" was pressed and some pair still fails: only the backgrounds can be changed then. */
const adjustFailed = ref(false)

const found = computed(() => (theme.value.preset === '' ? [] : contrastIssues(theme.value.colours)))
const serverOnly = computed(() => Object.entries(props.issues).filter(([field, message]) => field.startsWith('theme') && !found.value.some((issue) => issue.message === message)).map(([, message]) => message))

/** problemsOf are the contrast sentences that name `role` as the foreground, from the draft and from the server's refusal. */
function problemsOf(role: ThemeRole): string[] {
  const own = found.value.filter((issue) => issue.fg === role).map((issue) => issue.message)
  const server = props.issues[`theme.colours.${role}`]
  return server === undefined || own.includes(server) ? own : [...own, server]
}

/** adjusted says the colours differ from the combination they started from, so its card says so. */
const adjusted = computed(() => {
  const preset = themePresets.find((entry) => entry.key === theme.value.preset)
  return preset !== undefined && !sameValue(preset.colours, theme.value.colours)
})

function pick(key: ThemeDraft['preset']): void {
  const preset = themePresets.find((entry) => entry.key === key)
  adjustFailed.value = false
  theme.value = preset === undefined ? { ...theme.value, preset: '' } : { preset: preset.key, colours: { ...preset.colours }, touched: [] }
}

function change(role: ThemeRole, hex: string): void {
  adjustFailed.value = false
  const touched = new Set([...theme.value.touched, role])
  theme.value = { ...theme.value, colours: withColour(theme.value.colours, role, hex, touched), touched: [...touched] }
}

function adjust(): void {
  const colours = adjustContrast(theme.value.colours)
  adjustFailed.value = contrastIssues(colours).length > 0
  theme.value = { ...theme.value, colours }
}
</script>

<template>
  <fieldset class="theme">
    <legend>Cores da loja</legend>
    <div class="cards">
      <label
        class="card enc-check"
        :class="{ 'card--chosen': theme.preset === '' }"
      >
        <input
          type="radio"
          :name="`${prefix}-preset`"
          value=""
          :checked="theme.preset === ''"
          @change="pick('')"
        >
        <span class="card__body">
          <span class="card__name">Automática</span>
          <span class="card__hint">Usa o estilo e a Cor da loja.</span>
        </span>
      </label>
      <label
        v-for="preset in themePresets"
        :key="preset.key"
        class="card enc-check"
        :class="{ 'card--chosen': theme.preset === preset.key }"
      >
        <input
          type="radio"
          :name="`${prefix}-preset`"
          :value="preset.key"
          :checked="theme.preset === preset.key"
          @change="pick(preset.key)"
        >
        <span class="card__body">
          <span class="card__name">{{ preset.name }}</span>
          <span class="card__hint">{{ preset.dark ? 'Escuro' : 'Claro' }}<template v-if="theme.preset === preset.key && adjusted"> · com cores ajustadas</template></span>
          <span
            class="chips"
            aria-hidden="true"
          >
            <span
              v-for="role in ['ground', 'surface', 'text', 'button'] as const"
              :key="role"
              class="chip"
              :style="{ background: preset.colours[role] }"
            />
          </span>
        </span>
        <IconCheck
          v-if="theme.preset === preset.key"
          :size="16"
          aria-hidden="true"
        />
      </label>
    </div>

    <div
      v-if="found.length > 0 || serverOnly.length > 0"
      role="status"
      class="issues"
    >
      <p class="issues__title">
        <IconAlertTriangle
          :size="16"
          aria-hidden="true"
        />
        Estas cores ficam difíceis de ler:
      </p>
      <ul>
        <li
          v-for="issue in found"
          :key="`${issue.fg}-${issue.bg}`"
        >
          {{ issue.message }}
        </li>
        <li
          v-for="message in serverOnly"
          :key="message"
        >
          {{ message }}
        </li>
      </ul>
      <BaseButton
        v-if="found.length > 0"
        @click="adjust"
      >
        Ajustar contraste
      </BaseButton>
      <p
        v-if="adjustFailed && found.length > 0"
        class="issues__failed"
      >
        Algumas cores não chegam ao contraste mínimo com estes fundos. Mude um dos fundos.
      </p>
    </div>

    <details class="custom">
      <summary>Personalizar cores</summary>
      <p
        v-if="theme.preset === ''"
        class="hint"
      >
        Escolha uma combinação acima para ajustar as cores.
      </p>
      <div
        v-else
        class="roles"
      >
        <ColourField
          v-for="entry in themeRoles"
          :key="entry.role"
          :model-value="theme.colours[entry.role]"
          :label="entry.label"
          :hint="entry.hint"
          :problems="problemsOf(entry.role)"
          @update:model-value="change(entry.role, $event)"
        />
      </div>
    </details>
  </fieldset>
</template>

<style scoped>
.theme {
  display: flex;
  flex-direction: column;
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
p {
  margin: 0;
}
.hint {
  color: var(--enc-ink-secondary);
}
.cards {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(180px, 1fr));
  gap: var(--enc-space-2);
}
.card {
  align-items: flex-start;
  min-height: var(--enc-control-height, 32px);
  padding: var(--enc-space-2) var(--enc-space-3);
  border: 1px solid var(--enc-hairline);
  border-radius: var(--enc-radius-card);
  background: var(--enc-surface);
  cursor: pointer;
}
/* Selection is a 2 px inset ring (DESIGN.md); the filled radio, the check and the bold name say it without colour. */
.card--chosen {
  box-shadow: inset 0 0 0 2px var(--enc-accent);
  font-weight: 600;
}
.card:focus-within {
  outline: 2px solid var(--enc-accent);
  outline-offset: 2px;
}
.card input {
  flex: none;
  margin-top: 2px;
}
.card__body {
  display: flex;
  flex: 1;
  flex-direction: column;
  gap: var(--enc-space-1);
  min-width: 0;
}
.card__hint {
  color: var(--enc-ink-secondary);
  font-weight: 400;
}
.chips {
  display: flex;
  gap: var(--enc-space-1);
}
.chip {
  width: 24px;
  height: 24px;
  border: 1px solid var(--enc-secondary-border);
  border-radius: var(--enc-radius-badge);
}
.issues {
  display: flex;
  flex-direction: column;
  align-items: flex-start;
  gap: var(--enc-space-2);
  color: var(--enc-status-alert-text);
}
.issues__title {
  display: flex;
  align-items: center;
  gap: var(--enc-space-1);
  font-weight: 600;
}
.issues ul {
  margin: 0;
  padding-left: var(--enc-space-5);
}
.custom summary {
  min-height: var(--enc-control-height, 32px);
  font-weight: 600;
  cursor: pointer;
}
.roles {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(220px, 1fr));
  gap: var(--enc-space-3);
  padding-top: var(--enc-space-2);
}

@media (max-width: 640px) {
  .cards,
  .roles {
    grid-template-columns: 1fr;
  }
  .card {
    min-height: 48px;
  }
  .issues > .enc-button {
    align-self: stretch;
  }
}
</style>
