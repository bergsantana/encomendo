<script setup lang="ts">
/**
 * ImportStyleDialog is "Importar estilo": the owner picks a style file (the
 * JSON "Exportar estilo" writes), the dialog reads it, checks it all (the
 * checks live in `styleFile.ts`) and, only when it is whole, asks to apply it
 * naming the groups it replaces in the form. A refused file lists why, under
 * the editor's group names, and changes nothing. Applying fills the draft and
 * saves nothing (ADR 0037 section 10); the view does it on `apply`.
 */
import { BaseButton, BaseDialog } from '@encomendo/ui'
import { computed, ref, useId } from 'vue'

import { fileTooBig, groupProblems, type ParsedStyle, parseStyleFile, refusalTooBig, type StyleProblem, styleGroups } from '../styleFile'

const props = defineProps<{
  /** styleKeys are the page styles of the store's Modelo, which a file's `presentationKey` must be one of. */
  styleKeys: readonly string[]
}>()

const emit = defineEmits<{
  apply: [style: ParsedStyle]
  close: []
}>()

const prefix = useId()
const reading = ref(false)
/** style is the file that passed every check, waiting for the owner's "Importar estilo". */
const style = ref<ParsedStyle | null>(null)
const refusal = ref<{ message: string; problems: StyleProblem[] } | null>(null)

const groups = computed(() => (style.value === null ? [] : styleGroups(style.value).map((group) => group.label)))
const problemGroups = computed(() => groupProblems(refusal.value?.problems ?? []))

async function chosen(event: Event): Promise<void> {
  const input = event.target
  if (!(input instanceof HTMLInputElement) || input.files === null) return
  const file = input.files[0]
  // The same file can be chosen again after a fix.
  input.value = ''
  if (file === undefined) return
  refusal.value = null
  // Over the limit, the file is never read.
  if (fileTooBig(file.size)) {
    refusal.value = { message: refusalTooBig, problems: [] }
    return
  }
  reading.value = true
  try {
    const result = parseStyleFile(await file.text(), { styleKeys: props.styleKeys })
    if (result.ok) style.value = result.style
    else refusal.value = { message: result.message, problems: result.problems }
  } catch {
    refusal.value = { message: 'Não foi possível ler o arquivo.', problems: [] }
  } finally {
    reading.value = false
  }
}

function apply(): void {
  if (style.value !== null) emit('apply', style.value)
}
</script>

<template>
  <BaseDialog
    :title="style === null ? 'Importar estilo (JSON)' : 'Importar estilo?'"
    @close="emit('close')"
  >
    <div class="body">
      <template v-if="style === null">
        <div class="field">
          <label :for="`${prefix}-file`">Arquivo de estilo</label>
          <input
            :id="`${prefix}-file`"
            type="file"
            accept="application/json,.json"
            :aria-describedby="`${prefix}-hint`"
            :disabled="reading"
            @change="chosen"
          >
          <p
            :id="`${prefix}-hint`"
            class="hint"
          >
            Arquivo .json exportado do Encomendo, até 64 KB. Fotos não vêm no arquivo: envie-as no editor.
          </p>
        </div>
        <div
          v-if="refusal"
          class="refusal"
          role="alert"
        >
          <p>{{ refusal.message }}</p>
          <ul
            v-if="problemGroups.length > 0"
            class="groups"
          >
            <li
              v-for="group in problemGroups"
              :key="group.label"
            >
              <strong>{{ group.label }}</strong>
              <ul>
                <li
                  v-for="problem in group.problems"
                  :key="problem.path"
                >
                  <code>{{ problem.path }}</code>: {{ problem.message }}
                </li>
              </ul>
            </li>
          </ul>
        </div>
        <p
          v-if="reading"
          role="status"
          class="hint"
        >
          Lendo o arquivo…
        </p>
        <div class="buttons enc-sheet-actions">
          <BaseButton @click="emit('close')">
            Cancelar
          </BaseButton>
        </div>
      </template>
      <template v-else>
        <p>O arquivo substitui no formulário: {{ groups.join(', ') }}. Nada é salvo até você clicar em Salvar.</p>
        <div class="buttons enc-sheet-actions">
          <BaseButton
            variant="primary"
            @click="apply"
          >
            Importar estilo
          </BaseButton>
          <BaseButton @click="style = null">
            Voltar
          </BaseButton>
        </div>
      </template>
    </div>
  </BaseDialog>
</template>

<style scoped>
.body {
  display: flex;
  flex-direction: column;
  gap: 16px;
}
p {
  margin: 0;
}
.hint {
  color: var(--enc-ink-secondary);
}
.field {
  display: flex;
  flex-direction: column;
  gap: 4px;
}
.field label {
  font-weight: 600;
}
.field input[type='file'] {
  min-height: var(--enc-control-height, 32px);
  max-width: 100%;
}
.refusal {
  display: flex;
  flex-direction: column;
  gap: 8px;
  color: var(--enc-status-alert-text);
  font-weight: 600;
}
.refusal ul {
  margin: 4px 0 0;
  padding-left: 20px;
  font-weight: 400;
  color: var(--enc-ink);
}
.groups {
  padding-left: 0;
  list-style: none;
}
.refusal code {
  font-family: var(--enc-font-mono, monospace);
  overflow-wrap: anywhere;
}
.buttons {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
}
</style>
