<script setup lang="ts">
// Bir işin hatası, o işin yanında gösterilir. Ekrandaki kampanya eski olabilirse "Yenile" çıkar.
import { computed } from 'vue'
import type { CampaignState, Place } from './state'

const { campaign, place } = defineProps<{ campaign: CampaignState; place: Place }>()

const problem = computed(() => campaign.problems[place])
const outdated = computed(() => ['stale_version', 'connection_lost'].includes(problem.value?.code ?? ''))
</script>

<template>
  <div v-if="problem" class="note" :class="{ question: problem.code === 'needs_clarification' }" role="alert">
    <div>
      <p>{{ problem.message }}</p>
      <ul v-if="problem.problems.length">
        <li v-for="detail in problem.problems" :key="detail">{{ detail }}</li>
      </ul>
    </div>
    <button v-if="outdated && campaign.saved" type="button" :disabled="campaign.busy !== null" @click="campaign.load(campaign.saved.id, place)">
      Yenile
    </button>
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

ul {
  padding-left: 20px;
}
</style>
