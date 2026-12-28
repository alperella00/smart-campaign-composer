<script setup lang="ts">
// Onaylanan kampanya: ne istendi, kime ve ne gönderildi. Onaydan sonra hiçbiri değişmez.
import type { Campaign } from './api'
import { channelNames, describeSource } from './describe'
import RuleList from './RuleList.vue'
import type { CampaignState } from './state'

defineProps<{ campaign: CampaignState; saved: Campaign }>()
</script>

<template>
  <section class="card" aria-labelledby="sent">
    <h2 id="sent">Ne gönderildi?</h2>
    <h3>Brief</h3>
    <p class="text">{{ saved.brief }}</p>
    <h3>
      Kitle <span class="muted">{{ describeSource(saved.rule_source, 'çıkardı') }}</span>
    </h3>
    <RuleList :rule="saved.rule" />
    <template v-for="channel in campaign.selected" :key="channel">
      <h3>
        {{ channelNames[channel] }} <span class="muted">{{ describeSource(saved[`${channel}_source`], 'yazdı') }}</span>
      </h3>
      <p v-if="channel === 'email'" class="text subject">{{ saved.email_subject }}</p>
      <p class="text">{{ channel === 'sms' ? saved.sms_body : saved.email_body }}</p>
    </template>
  </section>
</template>

<style scoped>
.card {
  margin-top: 24px;
}

h3 {
  margin-top: 18px;
  font-size: 15px;
  font-weight: 600;
}

h3 .muted {
  margin-left: 8px;
  font-weight: 400;
}

.text {
  margin-top: 4px;
  overflow-wrap: anywhere;
  white-space: pre-line;
}

.subject {
  font-weight: 600;
}
</style>
