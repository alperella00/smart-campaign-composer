<script setup lang="ts">
import { reactive } from 'vue'
import AudienceCard from './AudienceCard.vue'
import BriefCard from './BriefCard.vue'
import { CampaignState } from './state'
import StepBar from './StepBar.vue'

const campaign = reactive(new CampaignState()) as CampaignState
const id = Number(new URLSearchParams(location.search).get('campaign'))
if (id) void campaign.load(id)
</script>

<template>
  <StepBar active="Kitle" />
  <main>
    <div v-if="id && !campaign.saved" class="card" role="status">
      <p v-if="campaign.problem">{{ campaign.problem.message }}</p>
      <p v-else>Kampanya açılıyor…</p>
      <button v-if="campaign.problem?.code === 'offline'" type="button" @click="campaign.load(id)">Tekrar dene</button>
    </div>
    <p v-else-if="campaign.saved && campaign.saved.status !== 'draft'" class="card">Bu kampanya onaylandı. Gönderim ekranı hazırlanıyor.</p>
    <template v-else>
      <BriefCard :campaign="campaign" />
      <template v-if="campaign.saved && campaign.reach">
        <div class="line" aria-hidden="true"></div>
        <AudienceCard :campaign="campaign" :saved="campaign.saved" :reach="campaign.reach" />
      </template>
    </template>
  </main>
</template>

<style scoped>
main {
  max-width: 1200px;
  margin: 24px auto;
  padding: 0 24px;
}

.line {
  width: 2px;
  height: 36px;
  margin: 0 auto;
  background: var(--accent);
  box-shadow: 0 14px 16px 2px rgb(185 53 38 / 35%);
}

.card > button {
  margin-top: 14px;
}
</style>
