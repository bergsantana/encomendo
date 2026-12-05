<script setup lang="ts">
/**
 * ContaView is "Minha conta", open to every role: the member's name and
 * e-mail (read only), the store and the role there, and the group "Avisos
 * por e-mail" with the switch for store page orders and, while Meta is on in
 * the server, the one for new Interessados (ADR 0043). A switch saves at once
 * and is per store.
 */
import { BaseButton, PageHeader, PageSection } from '@encomendo/ui'
import { storeToRefs } from 'pinia'
import { computed, onMounted, ref, useId, watch } from 'vue'

import { roleLabel } from '../../members/roles'
import { useSessionStore } from '../../../stores/session'
import { useAccountStore } from '../store'

const store = useAccountStore()
const { membership, loading, loadError, saving, notice, saveError, conflict } = storeToRefs(store)
const { user } = storeToRefs(useSessionStore())
const hintId = useId()

onMounted(() => store.open())

// What the switch shows: it flips at once, and goes back to what the server last said if the save is refused.
const shown = ref(false)
const shownLeads = ref(false)
watch(
  () => membership.value?.notifyStoreOrders,
  (saved) => (shown.value = saved ?? false),
  { immediate: true },
)
watch(
  () => membership.value?.notifyNewLeads,
  (saved) => (shownLeads.value = saved ?? false),
  { immediate: true },
)

/** statusText is what the live region says: the wait for the membership, or that the switch was saved. */
const statusText = computed(() => (loading.value && membership.value === null && loadError.value === null ? 'Carregando…' : (notice.value ?? '')))

/**
 * toggled saves a switch the moment it changes. The switch stays enabled while saving, so the keyboard keeps its
 * place; a change meanwhile is put back, and a refused save puts the switch where the server last said.
 */
async function toggled(event: Event, which: 'orders' | 'leads'): Promise<void> {
  if (!(event.target instanceof HTMLInputElement)) return
  const shownOf = which === 'orders' ? shown : shownLeads
  if (saving.value) {
    event.target.checked = shownOf.value
    return
  }
  shownOf.value = event.target.checked
  const saved = await (which === 'orders' ? store.setStoreOrders(shownOf.value) : store.setNewLeads(shownOf.value))
  if (!saved) shownOf.value = (which === 'orders' ? membership.value?.notifyStoreOrders : membership.value?.notifyNewLeads) ?? false
}
</script>

<template>
  <section class="conta">
    <PageHeader title="Minha conta" />

    <div class="sheets">
      <PageSection
        title="Seus dados"
        surface
      >
        <dl class="facts">
          <div>
            <dt>Nome</dt>
            <dd>{{ user?.name }}</dd>
          </div>
          <div>
            <dt>E-mail</dt>
            <dd>{{ user?.email }}</dd>
          </div>
        </dl>
      </PageSection>

      <div
        v-if="loadError"
        class="alert"
      >
        <p role="alert">
          {{ loadError }}
        </p>
        <BaseButton @click="store.open()">
          Tentar de novo
        </BaseButton>
      </div>

      <template v-if="membership">
        <PageSection
          title="Nesta loja"
          surface
        >
          <p>Loja: {{ membership.storeName }}</p>
          <p>Papel: {{ roleLabel(membership.role) }}</p>
        </PageSection>

        <fieldset>
          <legend>Avisos por e-mail</legend>
          <label class="enc-check">
            <input
              type="checkbox"
              role="switch"
              :checked="shown"
              :aria-disabled="saving"
              :aria-describedby="hintId"
              @change="toggled($event, 'orders')"
            >
            Avisar quando chegar um pedido pela página da loja
          </label>
          <label
            v-if="membership.notifyNewLeads !== undefined"
            class="enc-check"
          >
            <input
              type="checkbox"
              role="switch"
              :checked="shownLeads"
              :aria-disabled="saving"
              :aria-describedby="hintId"
              @change="toggled($event, 'leads')"
            >
            Avisar quando chegar um novo interessado
          </label>
          <p
            :id="hintId"
            class="muted"
          >
            Vale só para esta loja.
          </p>
          <div
            v-if="saveError"
            class="alert"
          >
            <p role="alert">
              {{ saveError }}
            </p>
            <BaseButton
              v-if="conflict"
              @click="store.open()"
            >
              Recarregar
            </BaseButton>
          </div>
        </fieldset>
      </template>
    </div>
    <!-- Always in the page, so a screen reader hears the text arrive: "Carregando…", "Aviso ligado.". -->
    <p role="status">
      {{ statusText }}
    </p>
  </section>
</template>

<style scoped>
.conta {
  display: flex;
  flex-direction: column;
  align-items: flex-start;
  gap: var(--enc-space-4);
}
p {
  margin: 0;
}
/* Who you are, what you are in this store, and the notices you chose: one sheet each, two to a row from 900 px. */
.sheets {
  display: grid;
  grid-template-columns: minmax(0, 1fr);
  gap: var(--enc-space-4);
  align-items: start;
  width: 100%;
}
.sheets > .alert {
  grid-column: 1 / -1;
}
.facts {
  display: flex;
  flex-direction: column;
  gap: var(--enc-space-2);
  margin: 0;
}
.facts dt {
  color: var(--enc-ink-secondary);
}
.facts dd {
  margin: 0;
  font-weight: 600;
  overflow-wrap: anywhere;
}
fieldset {
  display: flex;
  flex-direction: column;
  gap: var(--enc-space-2);
  min-width: 0;
  margin: 0;
  padding: 19px 21px;
  /* A ring and no border, so the legend sits inside the sheet as its title (a border would cut through it). */
  border: 0;
  border-radius: var(--enc-radius-card);
  background: var(--enc-surface);
  box-shadow: 0 0 0 1px var(--enc-hairline);
}
/* Floated, the legend is an ordinary line of the sheet, so the sheet's top edge is not drawn through it. */
legend {
  float: left;
  width: 100%;
  margin-bottom: var(--enc-space-3);
  padding: 0;
  font-size: var(--enc-text-section, 19px);
  font-weight: 600;
  line-height: 1.25;
  letter-spacing: -0.012em;
}
legend + * {
  clear: both;
}
.muted {
  color: var(--enc-ink-secondary);
}
.alert {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: var(--enc-space-2) var(--enc-space-3);
}
[role='alert'] {
  color: var(--enc-status-alert-text);
  font-weight: 600;
}
[role='status'] {
  font-weight: 600;
}

@media (min-width: 900px) {
  .sheets {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }
}

/* Phone: one full-width column. */
@media (max-width: 640px) {
  .conta {
    align-items: stretch;
  }
  fieldset {
    padding: 13px 14px;
  }
}
</style>
