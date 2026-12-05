<script setup lang="ts">
/**
 * AdvanceButtons is "Próximo status": the normal next step as the one primary
 * "Mover para {status}", every other status the API allows behind "Outros
 * status", and, under the buttons, the message of the guard that refused the
 * last move. The moves are the API's (never one the client worked out); this
 * only picks which of them is shown first: the first move that lies after the
 * order's current status in its workflow, so a jump straight to the handover
 * is never the button within easy reach. With no move ahead (only moves back
 * within the phase) there is no primary. The status words are the order's own
 * workflow's.
 */
import type { Order } from '@encomendo/api'
import { BaseButton, IconChevronDown, PageSection } from '@encomendo/ui'
import { computed, ref, useId, watch } from 'vue'

type Move = Order['moves'][number]

const props = defineProps<{
  moves: Order['moves']
  /** current is the key of the order's status. */
  current: string
  /** statuses is the order's workflow, in order; it only tells which moves lie ahead. */
  statuses: Order['workflow']['statuses']
  guardMessage: string | null
  busy: boolean
  /** secondary drops the move to an outlined button while another action is the order's next step, such as a tracking code that moves it by itself (admin v2). */
  secondary?: boolean
}>()

const emit = defineEmits<{
  advance: [status: Move]
}>()

const othersId = useId()
const showOthers = ref(false)

/** primary is the first allowed move whose status comes after the current one in the workflow. */
const primary = computed<Move | undefined>(() => {
  const keys = props.statuses.map((status) => status.key)
  const here = keys.indexOf(props.current)
  if (here < 0) return undefined
  return props.moves.find((move) => keys.indexOf(move.key) > here)
})

const others = computed(() => props.moves.filter((move) => move.key !== primary.value?.key))

// A move changes the order (or opens its dialog): the next look starts closed.
watch(
  () => props.moves,
  () => {
    showOthers.value = false
  },
)

function choose(move: Move): void {
  showOthers.value = false
  emit('advance', move)
}
</script>

<template>
  <PageSection
    v-if="moves.length > 0"
    class="advance"
    title="Próximo status"
    aria-label="Próximo status"
  >
    <div class="buttons">
      <BaseButton
        v-if="primary"
        :variant="secondary ? 'secondary' : 'primary'"
        :disabled="busy"
        @click="choose(primary)"
      >
        Mover para {{ primary.label }}
      </BaseButton>
      <BaseButton
        v-if="others.length > 0"
        class="others"
        variant="quiet"
        :aria-expanded="showOthers"
        :aria-controls="othersId"
        @click="showOthers = !showOthers"
      >
        Outros status
        <IconChevronDown
          class="chevron"
          :class="{ 'chevron--open': showOthers }"
          :size="16"
          stroke-width="2"
          aria-hidden="true"
        />
      </BaseButton>
    </div>
    <div
      v-if="showOthers"
      :id="othersId"
      class="buttons"
    >
      <BaseButton
        v-for="move in others"
        :key="move.key"
        :disabled="busy"
        @click="choose(move)"
      >
        Mover para {{ move.label }}
      </BaseButton>
    </div>
    <p
      v-if="guardMessage"
      role="alert"
    >
      {{ guardMessage }}
    </p>
  </PageSection>
</template>

<style scoped>
.buttons {
  display: flex;
  flex-wrap: wrap;
  gap: var(--enc-space-2);
}
p {
  margin: 0;
}
/* "Outros status" is a button with a chevron that turns over while the list is open. */
.others {
  display: inline-flex;
  align-items: center;
  gap: var(--enc-space-1);
}
.chevron {
  transition: transform var(--enc-duration, 120ms) var(--enc-ease, ease-out);
}
.chevron--open {
  transform: rotate(180deg);
}
[role='alert'] {
  color: var(--enc-status-alert-text);
  font-weight: 600;
}

@media (max-width: 640px) {
  .buttons {
    flex-direction: column;
  }
  /* The disclosure keeps the control height but not the row: only the primary move fills it. */
  .others {
    align-self: flex-start;
    /* Same optical alignment as the other quiet buttons: the words line up with the heading above. */
    margin-left: -15px;
  }
}
</style>
