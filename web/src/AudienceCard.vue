<script setup lang="ts">
import { computed } from 'vue'
import type { Campaign, Channel, Reach } from './api'
import { describeRule, describeSource, formatNumber } from './describe'
import ProblemNote from './ProblemNote.vue'
import type { CampaignState } from './state'

const { campaign, saved, reach } = defineProps<{ campaign: CampaignState; saved: Campaign; reach: Reach }>()

const channels = computed((): { key: Channel; name: string; people: number }[] => [
  { key: 'sms', name: 'SMS', people: reach.sms },
  { key: 'email', name: 'Email', people: reach.email },
])

function toggle(channel: Channel, event: Event) {
  void campaign.setChannel(channel, (event.target as HTMLInputElement).checked)
}
</script>

<template>
  <section class="card" aria-labelledby="audience">
    <div class="row">
      <div>
        <h2 id="audience">Kitle</h2>
        <p class="muted">{{ describeSource(saved.rule_source, 'çıkardı') }}</p>
      </div>
      <p>
        <strong>{{ formatNumber(reach.matched) }}</strong> <span class="muted">/ {{ formatNumber(reach.total) }} kişi</span>
      </p>
    </div>
    <p v-if="saved.notice" class="notice">{{ saved.notice }}</p>
    <dl>
      <div v-for="(label, i) in describeRule(saved.rule)" :key="i">
        <dt class="muted">{{ label.name }}</dt>
        <dd>{{ label.value }}</dd>
      </div>
    </dl>
    <fieldset :disabled="campaign.busy !== null">
      <legend class="muted">Hangi kanallardan gitsin?</legend>
      <label v-for="c in channels" :key="c.key">
        <input type="checkbox" :checked="campaign.channels[c.key]" @change="toggle(c.key, $event)" />
        <span>{{ c.name }} <span class="muted">{{ formatNumber(c.people) }} kişi</span></span>
      </label>
    </fieldset>
    <ProblemNote :campaign="campaign" place="channels" />
  </section>
</template>

<style scoped>
strong {
  font-size: 28px;
  font-weight: 500;
}

.notice {
  margin-top: 16px;
  padding: 10px 14px;
  background: var(--field);
  border-left: 3px solid var(--uncertain);
  border-radius: 0 10px 10px 0;
}

dl {
  display: flex;
  flex-wrap: wrap;
  gap: 16px 40px;
  margin: 18px 0;
}

dd {
  font-weight: 500;
}

fieldset {
  display: flex;
  flex-wrap: wrap;
  gap: 12px;
  padding: 0;
  border: 0;
}

legend {
  margin-bottom: 6px;
  padding: 0;
}

label {
  display: flex;
  flex: 1;
  align-items: center;
  gap: 12px;
  min-width: 200px;
  padding: 12px 14px;
  background: var(--field);
  border: 1px solid var(--line);
  border-radius: 12px;
  cursor: pointer;
}

input {
  width: 20px;
  height: 20px;
  accent-color: var(--accent);
}
</style>
