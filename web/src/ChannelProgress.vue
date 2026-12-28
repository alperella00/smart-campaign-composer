<script setup lang="ts">
import { computed } from 'vue'
import type { Channel, MessageStatus, Pause } from './api'
import { channelNames, formatNumber, statusNames } from './describe'

const { channel, counts, pause } = defineProps<{ channel: Channel; counts: Record<MessageStatus, number>; pause: Pause | undefined }>()

const statuses = Object.keys(statusNames) as MessageStatus[]
const total = computed(() => statuses.reduce((sum, status) => sum + counts[status], 0))
const waiting = computed(() => counts.queued + counts.retry_wait + counts.sending)
</script>

<template>
  <section :aria-label="`${channelNames[channel]} gönderimi`">
    <div class="row">
      <h3>{{ channelNames[channel] }}</h3>
      <p>
        <strong>{{ formatNumber(counts.sent) }}</strong> <span class="muted">/ {{ formatNumber(total) }} gönderildi</span>
      </p>
    </div>
    <progress :value="total - waiting" :max="total || 1" :aria-label="`${channelNames[channel]}: biten mesajlar`"></progress>
    <div v-if="pause && waiting > 0" class="notice">
      <p>
        {{ channelNames[channel] }} gönderimi durdu, {{ new Date(pause.until).toLocaleTimeString('tr-TR') }} sonrasında kendiliğinden sürecek.
      </p>
      <p class="muted">Provider'ın cevabı: {{ pause.reason }}</p>
    </div>
    <dl>
      <div v-for="status in statuses" :key="status" :class="[status, { none: counts[status] === 0 }]">
        <dt>{{ statusNames[status] }}</dt>
        <dd>{{ formatNumber(counts[status]) }}</dd>
      </div>
    </dl>
  </section>
</template>

<style scoped>
section {
  padding: 16px 18px;
  background: var(--field);
  border: 1px solid var(--line);
  border-radius: 16px;
}

h3 {
  font-size: 16px;
  font-weight: 600;
}

strong {
  font-size: 28px;
  font-weight: 500;
  font-variant-numeric: tabular-nums;
}

progress {
  display: block;
  width: 100%;
  height: 8px;
  margin: 8px 0 14px;
  appearance: none;
  background: var(--line);
  border: 0;
  border-radius: 99px;
  overflow: hidden;
}

progress::-webkit-progress-bar {
  background: var(--line);
}

progress::-webkit-progress-value {
  background: var(--success);
}

progress::-moz-progress-bar {
  background: var(--success);
}

.notice {
  margin: 0 0 14px;
  background: var(--card);
}

dl > div {
  display: flex;
  justify-content: space-between;
  padding: 5px 0;
  border-top: 1px solid var(--line);
}

dd {
  font-weight: 600;
  font-variant-numeric: tabular-nums;
}

.sent {
  color: var(--success);
}

.failed {
  color: var(--error);
}

.unknown {
  color: var(--uncertain);
}

.none {
  color: var(--muted);
}
</style>
