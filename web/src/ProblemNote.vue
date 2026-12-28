<script setup lang="ts">
// Bir işin hatası, o işin yanında gösterilir. Sürüm eskiyse "Yenile" çıkar.
import type { CampaignState, Place } from './state'

defineProps<{ campaign: CampaignState; place: Place }>()
</script>

<template>
  <div v-if="campaign.problem?.place === place" class="note" :class="{ question: campaign.problem.code === 'needs_clarification' }" role="alert">
    <p>{{ campaign.problem.message }}</p>
    <button v-if="campaign.problem.code === 'stale_version' && campaign.saved" type="button" @click="campaign.load(campaign.saved.id)">Yenile</button>
  </div>
</template>

<style scoped>
.note {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 16px;
  margin-top: 16px;
  padding: 12px 16px;
  color: var(--error);
  background: var(--field);
  border-left: 3px solid currentcolor;
  border-radius: 0 10px 10px 0;
}

.question {
  color: var(--text);
  border-color: var(--uncertain);
}
</style>
