<script setup lang="ts">
import { computed } from 'vue'
import type { Campaign, Channel, Field } from './api'
import { channelNames, describeSource } from './describe'
import ProblemNote from './ProblemNote.vue'
import type { CampaignState } from './state'
import { longest } from './text'

const { campaign, saved, channel } = defineProps<{ campaign: CampaignState; saved: Campaign; channel: Channel }>()

/** rows yoksa tek satırlık kutudur. Sınırı onayda Go da kontrol eder. */
const fields: Record<Channel, { key: Field; label: string; rows?: number; limit?: number }[]> = {
  sms: [{ key: 'sms_body', label: 'Metin', rows: 3, limit: 160 }],
  email: [
    { key: 'email_subject', label: 'Konu', limit: 80 },
    { key: 'email_body', label: 'Metin', rows: 7 },
  ],
}

const name = channelNames[channel]
const writing = computed(() => campaign.writing?.channel === channel)
const button = computed(() => {
  if (writing.value) return 'Yazılıyor…'
  return campaign.hasText(channel) ? 'Yeniden üret' : `${name}'i üret`
})
const only = computed(() => campaign.selected.length === 1 && !campaign.hasText(channel))

function count(key: Field) {
  return longest(campaign.text(channel, key), campaign.previews?.[channel].longest ?? [])
}
</script>

<template>
  <section class="card" :aria-label="`${name} metni`">
    <div class="row">
      <h2>{{ name }}</h2>
      <span v-if="writing" class="muted" role="status">{{ name }} yazılıyor…</span>
      <span v-else-if="campaign.hasText(channel)" class="muted">{{ describeSource(saved[`${channel}_source`], 'yazdı') }}</span>
    </div>
    <div v-for="field in fields[channel]" :key="field.key" class="field">
      <label :for="field.key">{{ field.label }}</label>
      <textarea v-if="field.rows" :id="field.key" :rows="field.rows" :value="campaign.text(channel, field.key)" readonly></textarea>
      <input v-else :id="field.key" type="text" :value="campaign.text(channel, field.key)" readonly />
      <p v-if="field.limit" class="muted counter" :class="{ over: count(field.key).length > field.limit }">
        {{ count(field.key).length }} / {{ field.limit }}<template v-if="count(field.key).person"> · en uzun alıcıda</template>
      </p>
    </div>
    <ProblemNote :campaign="campaign" :place="channel" />
    <div class="row end">
      <button type="button" :class="{ primary: only }" :disabled="campaign.busy !== null || campaign.briefChanged" @click="campaign.generate([channel])">
        {{ button }}
      </button>
    </div>
  </section>
</template>

<style scoped>
.field {
  margin-top: 14px;
}

label {
  display: block;
  margin-bottom: 6px;
  font-size: 14px;
  font-weight: 500;
}

.counter {
  margin-top: 6px;
  text-align: right;
  font-variant-numeric: tabular-nums;
}

.over {
  color: var(--error);
  font-weight: 600;
}

.end {
  justify-content: end;
  margin-top: 14px;
}
</style>
