<script setup lang="ts">
/**
 * JobCard is one job of the board: "{qtd}× {item}", its choices, "Pedido
 * P-0231", "Precisa chegar até", "Previsto", "Responsável" and the alert
 * "Pode atrasar" or "Atrasada" with its icon. Its actions follow where the
 * job is: "Iniciar" in Na fila; "Mover para {etapa}" and "Voltar para
 * {etapa}" in a stage; "Tudo certo" and "Com defeito" in the last one. The
 * responsável: the Dono and Admin "Escolher responsável" and "Tirar
 * responsável", a Funcionário "Pegar" and "Largar". Whoever cannot write sees
 * the card only. The dates, the alert and the assignee are the API's. Built
 * at workshop sizes up to 1023 px: the main move is a 64 px target.
 */
import type { ProductionJob } from '@encomendo/api'
import { BaseButton, IconUserMinus, IconUserPlus } from '@encomendo/ui'
import { computed } from 'vue'
import { RouterLink } from 'vue-router'

import AlertBadge from '../../../components/AlertBadge.vue'
import { formatCivilDate } from '../../../format'
import { alertOf, type CardPlan, choicesText } from '../board'

const props = defineProps<{
  job: ProductionJob
  plan: CardPlan
  canWrite: boolean
  canAssign: boolean
  /** myId is the signed-in person, whose own job "Largar" is offered on. */
  myId: string | null
  busy: boolean
}>()

const emit = defineEmits<{
  start: []
  next: []
  previous: []
  ok: []
  defect: []
  choose: []
  unassign: []
  take: []
  drop: []
}>()

const alert = computed(() => alertOf(props.job))
const choices = computed(() => choicesText(props.job))
const title = computed(() => `${props.job.quantity}× ${props.job.name}`)
const assignee = computed(() => props.job.assignee ?? null)
const open = computed(() => props.plan.kind !== 'done')
/** canTake is "Pegar": a Funcionário takes a job nobody has. The Dono and Admin choose the responsável instead. */
const canTake = computed(() => props.canWrite && !props.canAssign && open.value && assignee.value === null)
/** canDrop is "Largar": the responsável, when they are not one who chooses. */
const canDrop = computed(() => props.canWrite && !props.canAssign && open.value && assignee.value !== null && assignee.value.id === props.myId)
</script>

<template>
  <article
    class="job"
    :aria-label="title"
  >
    <AlertBadge
      v-if="alert"
      :kind="alert"
    />
    <h3>{{ title }}</h3>
    <p
      v-if="choices"
      class="muted"
    >
      {{ choices }}
    </p>
    <p>
      <RouterLink :to="{ name: 'order', params: { orderId: job.orderId } }">
        Pedido <span class="enc-code">{{ job.orderNumber }}</span>
      </RouterLink>
    </p>
    <p>Precisa chegar até <span class="enc-number">{{ formatCivilDate(job.arrivalLimit) }}</span></p>
    <p>Previsto: <span class="enc-number">{{ formatCivilDate(job.expectedDate) }}</span></p>
    <p>{{ assignee ? `Responsável: ${assignee.name}` : 'Sem responsável' }}</p>

    <div
      v-if="canWrite && open"
      class="actions"
    >
      <template v-if="plan.kind === 'queued'">
        <BaseButton
          class="main"
          :disabled="busy"
          :aria-label="`Iniciar: ${job.name}`"
          @click="emit('start')"
        >
          Iniciar
        </BaseButton>
      </template>
      <template v-else-if="plan.kind === 'stage'">
        <template v-if="plan.next !== null">
          <BaseButton
            class="main"
            :disabled="busy"
            :aria-label="`Mover para ${plan.next}: ${job.name}`"
            @click="emit('next')"
          >
            Mover para {{ plan.next }}
          </BaseButton>
        </template>
        <template v-else>
          <BaseButton
            class="main"
            :disabled="busy"
            :aria-label="`Tudo certo: ${job.name}`"
            @click="emit('ok')"
          >
            Tudo certo
          </BaseButton>
          <BaseButton
            :disabled="busy"
            :aria-label="`Com defeito: ${job.name}`"
            @click="emit('defect')"
          >
            Com defeito
          </BaseButton>
        </template>
        <BaseButton
          :disabled="busy"
          :aria-label="`Voltar para ${plan.previous}: ${job.name}`"
          @click="emit('previous')"
        >
          Voltar para {{ plan.previous }}
        </BaseButton>
      </template>

      <BaseButton
        v-if="canAssign"
        class="assign"
        variant="quiet"
        :disabled="busy"
        :aria-label="`Escolher responsável: ${job.name}`"
        @click="emit('choose')"
      >
        <IconUserPlus
          :size="18"
          stroke-width="2"
          aria-hidden="true"
        />
        Escolher responsável
      </BaseButton>
      <BaseButton
        v-if="canAssign && assignee"
        class="assign"
        variant="quiet"
        :disabled="busy"
        :aria-label="`Tirar responsável: ${job.name}`"
        @click="emit('unassign')"
      >
        <IconUserMinus
          :size="18"
          stroke-width="2"
          aria-hidden="true"
        />
        Tirar responsável
      </BaseButton>
      <BaseButton
        v-if="canTake"
        class="assign"
        variant="quiet"
        :disabled="busy"
        :aria-label="`Pegar: ${job.name}`"
        @click="emit('take')"
      >
        <IconUserPlus
          :size="18"
          stroke-width="2"
          aria-hidden="true"
        />
        Pegar
      </BaseButton>
      <BaseButton
        v-if="canDrop"
        class="assign"
        variant="quiet"
        :disabled="busy"
        :aria-label="`Largar: ${job.name}`"
        @click="emit('drop')"
      >
        <IconUserMinus
          :size="18"
          stroke-width="2"
          aria-hidden="true"
        />
        Largar
      </BaseButton>
    </div>
  </article>
</template>

<style scoped>
.job {
  display: flex;
  flex-direction: column;
  align-items: flex-start;
  gap: 6px;
  min-width: 0;
  padding: 13px 14px;
  border: 1px solid var(--enc-hairline);
  border-radius: var(--enc-radius-card);
  background: var(--enc-surface);
}
h3,
p {
  margin: 0;
  overflow-wrap: anywhere;
}
h3 {
  font-size: 1em;
  font-weight: 600;
}
.muted {
  color: var(--enc-ink-secondary);
}
.actions {
  display: flex;
  flex-direction: column;
  align-items: stretch;
  gap: 8px;
  width: 100%;
  margin-top: 6px;
}
/* A label such as "Mover para {etapa}" may be long: it wraps instead of widening the card. */
.actions .enc-button {
  height: auto;
  min-height: var(--enc-control-height);
  padding-block: 4px;
  white-space: normal;
}
/*
 * The assignment controls are quiet: the card's next step is the main move.
 * They keep the control height and shrink to their content; the offset is the
 * card's own padding, so the hover fill stays inside the border.
 */
.actions .enc-button.assign {
  align-self: flex-start;
  margin-left: -14px;
}
/* The main move is the card's one primary-height target (64 px in the workshop tier, the control height above 1023 px); it is not the screen's primary button. */
.actions .enc-button.main {
  min-height: var(--enc-primary-height, var(--enc-control-height));
}

/* Phone: the order link is a thumb target, not a line of text. */
@media (max-width: 640px) {
  .job a {
    display: inline-flex;
    align-items: center;
    /* A flex row drops the space between "Pedido" and the code; this puts it back. */
    gap: 0.3em;
    min-height: var(--enc-control-height);
  }
}
</style>
