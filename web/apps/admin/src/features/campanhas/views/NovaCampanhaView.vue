<script setup lang="ts">
/**
 * NovaCampanhaView is "Nova campanha" (`ads:manage`, ADR 0043, phase 5): the
 * form, the server's live count and "Enviar campanha" with its confirmation.
 * "Salvar rascunho" and a send both end on the campaign's page. The count and
 * the cost come from the server each time the template or the audience changes.
 */
import { PageHeader } from '@encomendo/ui'
import { storeToRefs } from 'pinia'
import { onBeforeUnmount, onMounted, watch } from 'vue'
import { useRouter } from 'vue-router'

import { formatMoney } from '../../../format'
import ConfirmDialog from '../../anuncios/components/ConfirmDialog.vue'
import AdsTabs from '../components/AdsTabs.vue'
import CampaignForm from '../components/CampaignForm.vue'
import { useCampaignStore } from '../campaignStore'
import { peopleWord } from '../labels'

const store = useCampaignStore()
const { draft, templates, preview, previewing, previewError, saving, saveError, saveFieldErrors, actionError, busy, confirming } = storeToRefs(store)
const router = useRouter()

onMounted(() => store.openNew())
onBeforeUnmount(() => store.leave())

watch(
  () => [draft.value.kind, draft.value.days, draft.value.leadStatus, draft.value.templateId],
  () => store.audienceChanged(),
)

async function save(): Promise<void> {
  const saved = await store.save()
  if (saved === null) return
  store.announce('Rascunho salvo.')
  await router.replace({ name: 'campaign', params: { campaignId: saved.id } })
}

async function send(): Promise<void> {
  const id = await store.confirmSend()
  if (id !== null) await router.replace({ name: 'campaign', params: { campaignId: id } })
}
</script>

<template>
  <section class="new">
    <PageHeader title="Nova campanha" />
    <AdsTabs current="campaigns" />
    <CampaignForm
      v-model:draft="draft"
      :templates="templates"
      :form-error="saveError"
      :field-errors="saveFieldErrors"
      :action-error="actionError"
      :saving="saving"
      :sending="busy"
      :preview="preview"
      :previewing="previewing"
      :preview-error="previewError"
      @save="save"
      @send="store.askToSend()"
    />
    <ConfirmDialog
      v-if="confirming && preview"
      title="Enviar a campanha?"
      :message="`Enviar para ${peopleWord(preview.recipients)}? Custo estimado: ${formatMoney(preview.estimatedCost.cents, preview.estimatedCost.currency)}, cobrado pela Meta na conta do WhatsApp da loja. Depois de começar, só dá para cancelar o que ainda não saiu.`"
      confirm="Enviar"
      :busy="busy"
      @confirm="send"
      @close="confirming = false"
    />
  </section>
</template>

<style scoped>
.new {
  display: flex;
  flex-direction: column;
  align-items: flex-start;
  gap: var(--enc-space-4);
}
</style>
