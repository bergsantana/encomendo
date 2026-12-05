import {
  ApiError,
  chooseStatusWorkflow,
  getSettings,
  listStatusWorkflows,
  type ProductionStageList,
  productionStages,
  setProductionStages,
  type StatusWorkflow,
  type TenantSettings,
  updateSettings,
} from '@encomendo/api'
import { defineStore } from 'pinia'
import { ref, shallowRef, watch } from 'vue'

import { api } from '../../api'
import { type FieldCheck, useForm } from '../../composables/useForm'
import { errorMessage, issuesByField } from '../../errorMessage'
import { useStoreFeaturesStore } from '../../stores/storeFeatures'
import { type DefaultsDraft, defaultsChecks, draftFromSettings, toUpdateRequest } from './defaultsForm'
import {
  checkStages,
  hasIssues,
  issuesFromFields,
  noIssues,
  removedStages,
  type StageDraft,
  type StageIssues,
  stageInUseMessage,
  stagesChanged,
  toStagesRequest,
} from './stagesForm'

const conflictMessage = 'Outra pessoa alterou as configurações. Recarregue para ver a versão atual.'
const fixTheFields = 'Confira os campos destacados.'
const notApprovedMessage = 'A conta no Asaas ainda não foi aprovada.'
const presetGoneMessage = 'Esta lista de status não está mais disponível. Recarregue para ver as listas atuais.'

/**
 * useSettingsStore backs Configurações: the status workflow presets and the
 * one in use, the store defaults and the production stages. Only the owner
 * opens the screen (`settings:write`); the API checks it again on every
 * write. Every write sends the version that was read, so someone saving first
 * shows as a conflict instead of being overwritten. The stage list has a
 * version of its own: it is saved with its own call, after the settings, and
 * only when it changed.
 */
export const useSettingsStore = defineStore('settings', () => {
  const settings = shallowRef<TenantSettings | null>(null)
  // What the owner just saved reaches the menu at once, so turning Estoque on shows its entry without a reload.
  const features = useStoreFeaturesStore()
  watch(settings, (saved) => {
    if (saved !== null) features.apply(saved)
  })
  const workflows = shallowRef<StatusWorkflow[]>([])
  /** stages is the store's "Etapas da produção" as saved; its version goes back with the next save. */
  const stages = shallowRef<ProductionStageList | null>(null)
  const stageIssues = shallowRef<StageIssues>(noIssues)
  /** stagesError is why the last save of the stages was refused, shown on the stage list. */
  const stagesError = ref<string | null>(null)
  const stagesConflict = ref(false)
  /** stagesNotice says the rest of the settings were saved when the stage list was refused after them; not in the design document. */
  const stagesNotice = ref<string | null>(null)
  /** loadError is why the last read failed, when the screen offers "Tentar de novo". */
  const loadError = ref<string | null>(null)
  /** formKey changes when the defaults form must start over from the settings, after a read or a save. */
  const formKey = ref(0)

  /** choosingId is the preset whose "Usar esta lista" is being saved. */
  const choosingId = ref<string | null>(null)
  const workflowNotice = ref<string | null>(null)
  const workflowError = ref<string | null>(null)
  const workflowConflict = ref(false)

  const defaults = useForm()
  const defaultsNotice = ref<string | null>(null)
  const defaultsConflict = ref(false)

  /**
   * open reads the settings, the presets and the stages. It also forgets the
   * messages of an earlier visit, so a notice never greets the owner on
   * returning.
   */
  async function open(): Promise<void> {
    loadError.value = null
    workflowNotice.value = null
    workflowError.value = null
    workflowConflict.value = false
    defaults.clear()
    defaultsNotice.value = null
    defaultsConflict.value = false
    stageIssues.value = noIssues
    stagesError.value = null
    stagesConflict.value = false
    stagesNotice.value = null
    try {
      const [read, presets, stageList] = await Promise.all([getSettings(api), listStatusWorkflows(api), productionStages(api)])
      settings.value = read
      workflows.value = presets.items
      stages.value = stageList
      formKey.value += 1
    } catch (failure) {
      if (!(failure instanceof ApiError)) throw failure
      loadError.value = errorMessage(failure)
    }
  }

  /** reload reads everything again ("Recarregar"), dropping the edits that lost the race. */
  async function reload(): Promise<void> {
    await open()
  }

  /**
   * chooseWorkflow switches the store's status list. New orders take it;
   * existing ones keep theirs. The settings answer replaces ours, so the next
   * save carries the new version.
   */
  async function chooseWorkflow(workflow: StatusWorkflow): Promise<void> {
    const current = settings.value
    if (current === null) return
    workflowNotice.value = null
    workflowError.value = null
    workflowConflict.value = false
    choosingId.value = workflow.id
    try {
      settings.value = await chooseStatusWorkflow(api, { workflowId: workflow.id, version: workflow.version, expectedVersion: current.version })
      workflowNotice.value = `Lista de status alterada. Os próximos pedidos usam ${workflow.name}.`
    } catch (failure) {
      if (!(failure instanceof ApiError)) throw failure
      workflowConflict.value = failure.code === 'version_conflict' || failure.code === 'workflow_not_found'
      workflowError.value = errorMessage(failure, { version_conflict: conflictMessage, workflow_not_found: presetGoneMessage, invalid: fixTheFields })
    } finally {
      choosingId.value = null
    }
  }

  /**
   * stageProblem is what a refused save of the stages says. `stage_in_use`
   * names the stage that still holds jobs in its `references`; if an answer
   * ever leaves it out, the first stage the person removed stands in.
   */
  function stageProblem(failure: ApiError, rows: readonly StageDraft[], saved: ProductionStageList): string {
    if (failure.code !== 'stage_in_use') return errorMessage(failure, { version_conflict: conflictMessage, invalid: fixTheFields })
    const name = failure.references[0]?.name ?? removedStages(rows, saved)[0]?.name
    return name === undefined ? errorMessage(failure) : stageInUseMessage(name)
  }

  /** saveStages sends the rows with the list's version and resolves whether they were saved; a refusal is kept for the stage list. */
  async function saveStages(rows: readonly StageDraft[], saved: ProductionStageList): Promise<boolean> {
    try {
      stages.value = await setProductionStages(api, toStagesRequest(rows, saved.version))
      return true
    } catch (failure) {
      if (!(failure instanceof ApiError)) throw failure
      stagesConflict.value = failure.code === 'version_conflict'
      stageIssues.value = issuesFromFields(issuesByField(failure))
      stagesError.value = stageProblem(failure, rows, saved)
      stagesNotice.value = 'As outras configurações foram salvas.'
      return false
    }
  }

  /**
   * saveDefaults sends every field with the version read, and resolves whether
   * everything was saved. With Produção on, the stage list is checked first
   * and saved after the settings, with its own call and version, when it
   * changed.
   */
  async function saveDefaults(draft: DefaultsDraft, rows: readonly StageDraft[]): Promise<boolean> {
    const current = settings.value
    if (current === null) return false
    defaultsNotice.value = null
    defaultsConflict.value = false
    stagesError.value = null
    stagesConflict.value = false
    stagesNotice.value = null
    const saved = stages.value
    const withStages = draft.productionEnabled && saved !== null
    stageIssues.value = withStages ? checkStages(rows) : noIssues
    const stageCheck: FieldCheck[] = hasIssues(stageIssues.value) ? [['stages', '', fixTheFields]] : []
    const settingsSaved = await defaults.attempt([...defaultsChecks(draft), ...stageCheck], { byCode: { version_conflict: conflictMessage, invalid: fixTheFields, account_not_approved: notApprovedMessage } }, async () => {
      try {
        settings.value = await updateSettings(api, toUpdateRequest(draft, current))
      } catch (failure) {
        defaultsConflict.value = failure instanceof ApiError && failure.code === 'version_conflict'
        throw failure
      }
    })
    if (!settingsSaved) return false
    if (withStages && saved !== null && stagesChanged(rows, saved) && !(await saveStages(rows, saved))) return false
    defaultsNotice.value = 'Configurações salvas.'
    formKey.value += 1
    return true
  }

  /** payingChoice is true while the suggestion's "Ligar" or "Agora não" is being saved. */
  const payingChoice = ref(false)
  /** payingError is why a refused choice of "Pagar ao fazer o pedido" says; the suggestion shows it. */
  const payingError = ref<string | null>(null)

  /**
   * choosePaysAtCheckout saves the answer to the suggestion at once ("Ligar"
   * or "Agora não"): the settings as read, with only that switch changed.
   * "Agora não" stores off, which ends the suggestion for good (ADR 0046).
   */
  async function choosePaysAtCheckout(on: boolean): Promise<boolean> {
    const current = settings.value
    if (current === null || payingChoice.value) return false
    payingError.value = null
    payingChoice.value = true
    try {
      const body = toUpdateRequest({ ...draftFromSettings(current), paysAtCheckout: on }, current)
      settings.value = await updateSettings(api, { ...body, paysAtCheckout: on })
      return true
    } catch (failure) {
      if (!(failure instanceof ApiError)) throw failure
      defaultsConflict.value = failure.code === 'version_conflict'
      payingError.value = errorMessage(failure, { version_conflict: conflictMessage, account_not_approved: notApprovedMessage, invalid: fixTheFields })
      return false
    } finally {
      payingChoice.value = false
    }
  }

  return {
    settings,
    workflows,
    stages,
    stageIssues,
    stagesError,
    stagesConflict,
    stagesNotice,
    loadError,
    formKey,
    choosingId,
    workflowNotice,
    workflowError,
    workflowConflict,
    saving: defaults.submitting,
    defaultsError: defaults.error,
    defaultsFieldErrors: defaults.fieldErrors,
    defaultsNotice,
    defaultsConflict,
    open,
    reload,
    chooseWorkflow,
    saveDefaults,
    payingChoice,
    payingError,
    choosePaysAtCheckout,
  }
})
