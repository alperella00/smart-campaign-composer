<script setup lang="ts">
// Metnin gerçek bir alıcıda nasıl görüneceği. Kutudaki metni gösterir, kaydedilmemiş olsa da.
import { computed, ref } from 'vue'
import type { Channel, Field, Preview } from './api'
import { limitedField } from './approval'
import { channelNames } from './describe'
import type { CampaignState } from './state'
import { fill } from './text'

const { campaign, previews } = defineProps<{ campaign: CampaignState; previews: Record<Channel, Preview> }>()

const chosen = ref<Channel>('sms')
const channel = computed(() => campaign.selected.find((c) => c === chosen.value) ?? campaign.selected[0] ?? 'sms')

const wantsLongest = ref(false)
/** Metinde değişken yoksa null'dır: herkese aynı uzunlukta gider. */
const longest = computed(() => campaign.longest(channel.value, limitedField[channel.value]).person)
const person = computed(() => (wantsLongest.value && longest.value) || previews[channel.value].example)

const filled = (field: Field) => (person.value ? fill(campaign.text(channel.value, field), person.value) : '')
</script>

<template>
  <section class="card" aria-labelledby="preview">
    <div class="row">
      <h2 id="preview">Önizleme</h2>
      <div v-if="campaign.selected.length > 1" class="choice" role="group" aria-label="Önizlenen kanal">
        <button v-for="c in campaign.selected" :key="c" type="button" :aria-pressed="c === channel" @click="chosen = c">{{ channelNames[c] }}</button>
      </div>
    </div>
    <p v-if="!person" class="muted">{{ channelNames[channel] }} alabilecek kimse yok.</p>
    <template v-else>
      <div class="message">
        <p v-if="channel === 'email'" class="subject">{{ filled('email_subject') }}</p>
        <p>{{ filled(channel === 'sms' ? 'sms_body' : 'email_body') }}</p>
      </div>
      <div class="row">
        <p class="muted">{{ person.first_name ?? 'İsmi kayıtlı değil' }}, {{ person.city }}</p>
        <div class="choice" role="group" aria-label="Önizlenen alıcı">
          <button type="button" :aria-pressed="!wantsLongest || !longest" @click="wantsLongest = false">Örnek kişi</button>
          <button type="button" :aria-pressed="wantsLongest && longest !== null" :disabled="!longest" @click="wantsLongest = true">En uzun alıcı</button>
        </div>
      </div>
    </template>
  </section>
</template>

<style scoped>
.choice {
  display: flex;
  gap: 4px;
}

.choice button {
  padding: 5px 12px;
  color: var(--muted);
  font-size: 14px;
  background: none;
  box-shadow: none;
}

.choice button[aria-pressed='true'] {
  color: var(--text);
  background: #e3dfd8;
}

.message {
  min-height: 48px;
  margin: 14px 0;
  padding: 12px 16px;
  overflow-wrap: anywhere;
  white-space: pre-line;
  background: var(--field);
  border: 1px solid var(--line);
  border-radius: 16px;
}

.subject {
  margin-bottom: 8px;
  font-weight: 600;
}
</style>
