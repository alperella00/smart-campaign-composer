<script setup lang="ts">
import { computed } from 'vue'
import type { Campaign, Channel, Field } from './api'
import { channelNames, describeSource } from './describe'
import PreviousText from './PreviousText.vue'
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
const closed = computed(() => campaign.busy !== null || campaign.briefChanged)
/** Yeni brief beklenirken de kapalıdır: kitle gelince metinler silinir, yazılan boşa giderdi. */
const locked = computed(() => writing.value || campaign.busy === 'brief')

function type(key: Field, event: Event) {
  campaign.texts[key] = (event.target as HTMLInputElement | HTMLTextAreaElement).value
}

function count(key: Field) {
  return longest(campaign.text(channel, key), campaign.previews?.[channel].longest ?? [])
}
</script>

<template>
  <section class="card" :aria-label="`${name} metni`">
    <div class="row">
      <h2>{{ name }}</h2>
      <span v-if="writing" class="muted" role="status">{{ name }} yazılıyor…</span>
      <span v-else-if="campaign.unsaved(channel).length" class="unsaved">Kaydedilmedi</span>
      <span v-else-if="campaign.hasText(channel)" class="muted">{{ describeSource(saved[`${channel}_source`], 'yazdı') }}</span>
    </div>
    <div v-for="field in fields[channel]" :key="field.key" class="field">
      <label :for="field.key">{{ field.label }}</label>
      <textarea v-if="field.rows" :id="field.key" :rows="field.rows" :value="campaign.text(channel, field.key)" :readonly="locked" @input="type(field.key, $event)"></textarea>
      <input v-else :id="field.key" type="text" :value="campaign.text(channel, field.key)" :readonly="locked" @input="type(field.key, $event)" />
      <p v-if="field.limit" class="muted counter" :class="{ over: count(field.key).length > field.limit }">
        {{ count(field.key).length }} / {{ field.limit }}<template v-if="count(field.key).person"> · en uzun alıcıda</template>
      </p>
    </div>
    <ProblemNote :campaign="campaign" :place="channel" />
    <form class="actions" @submit.prevent="campaign.change(channel)">
      <input
        v-model="campaign.requests[channel]"
        type="text"
        placeholder="Ne değişsin? Örneğin: daha samimi olsun"
        :aria-label="`${name}: ne değişsin?`"
        :disabled="!campaign.hasText(channel)"
      />
      <button type="submit" :disabled="closed || !campaign.hasText(channel) || campaign.requests[channel].trim() === ''">Değiştir</button>
      <button type="button" :class="{ primary: only }" :disabled="closed" @click="campaign.generate([channel])">{{ button }}</button>
    </form>
    <PreviousText v-if="campaign.previous[channel]" :previous="campaign.previous[channel]" :disabled="campaign.busy !== null" @restore="campaign.restore(channel)" />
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

.actions {
  display: flex;
  flex-wrap: wrap;
  gap: 10px;
  margin-top: 14px;
}

.actions input {
  flex: 1;
  width: auto;
  min-width: 220px;
}
</style>
