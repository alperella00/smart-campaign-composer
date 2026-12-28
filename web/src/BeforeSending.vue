<script setup lang="ts">
import { computed } from 'vue'
import type { Campaign, Reach } from './api'
import { blockers, textProblems } from './approval'
import { formatNumber } from './describe'
import type { CampaignState } from './state'

const { campaign, saved } = defineProps<{ campaign: CampaignState; saved: Campaign; reach: Reach }>()

const reasons = computed(() => blockers(campaign))
/** Uyarılar da kayıtlı metnindir; metin değişince kaydedilene kadar gösterilmez. */
const warnings = computed(() => (campaign.textsChanged || campaign.writing ? [] : saved.warnings))
const passed = computed(() => textProblems(campaign).length === 0 && warnings.value.length === 0)
</script>

<template>
  <section id="onay" class="card" aria-labelledby="before">
    <h2 id="before">Göndermeden önce</h2>
    <div v-if="reasons.length" class="notice closed">
      <p>Onay kapalı:</p>
      <ul>
        <li v-for="reason in reasons" :key="reason">{{ reason }}</li>
      </ul>
    </div>
    <label v-if="reach.everyone">
      <input v-model="campaign.everyoneConfirmed" type="checkbox" :disabled="campaign.busy !== null" />
      <span>Bütün kullanıcılara ({{ formatNumber(reach.matched) }} kişi) göndermek istiyorum</span>
    </label>
    <div v-if="warnings.length" class="notice">
      <p>Onayı durdurmaz, ama bir daha bak:</p>
      <ul>
        <li v-for="warning in warnings" :key="warning">{{ warning }}</li>
      </ul>
    </div>
    <p v-if="passed" class="passed">Metinler kontrolden geçti</p>
  </section>
</template>

<style scoped>
.closed {
  color: var(--error);
  border-color: currentcolor;
}

.notice p {
  font-weight: 600;
}

ul {
  padding-left: 20px;
}

label {
  display: flex;
  align-items: center;
  gap: 12px;
  margin-top: 16px;
  padding: 12px 14px;
  background: var(--field);
  border: 1px solid var(--line);
  border-radius: 12px;
  cursor: pointer;
}

.passed {
  margin-top: 16px;
  color: var(--success);
  font-weight: 600;
}
</style>
