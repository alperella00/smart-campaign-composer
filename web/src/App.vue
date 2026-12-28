<script setup lang="ts">
import { computed, reactive } from 'vue'
import AudienceCard from './AudienceCard.vue'
import BriefCard from './BriefCard.vue'
import SaveBar from './SaveBar.vue'
import { CampaignState } from './state'
import StepBar from './StepBar.vue'
import TextsSection from './TextsSection.vue'

const campaign = reactive(new CampaignState()) as CampaignState
const id = Number(new URLSearchParams(location.search).get('campaign'))
if (id) void campaign.load(id)

const drafting = computed(() => campaign.saved?.status === 'draft')
</script>

<template>
  <StepBar :active="drafting ? 'Metinler' : 'Kitle'" :links="drafting ? { Kitle: '#kitle', Metinler: '#metinler' } : {}" />
  <main :class="{ drafting }">
    <div v-if="id && !campaign.saved" class="card" role="status">
      <p v-if="campaign.problems.page">{{ campaign.problems.page.message }}</p>
      <p v-else>Kampanya açılıyor…</p>
      <button v-if="campaign.problems.page?.code === 'offline'" type="button" @click="campaign.load(id)">Tekrar dene</button>
    </div>
    <p v-else-if="campaign.saved && campaign.saved.status !== 'draft'" class="card">Bu kampanya onaylandı. Gönderim ekranı hazırlanıyor.</p>
    <template v-else>
      <BriefCard id="kitle" :campaign="campaign" />
      <template v-if="campaign.saved && campaign.reach">
        <div class="line" aria-hidden="true"></div>
        <AudienceCard :campaign="campaign" :saved="campaign.saved" :reach="campaign.reach" />
        <TextsSection :campaign="campaign" :saved="campaign.saved" />
      </template>
    </template>
  </main>
  <SaveBar v-if="drafting" :campaign="campaign" />
</template>

<style scoped>
main {
  max-width: 1200px;
  margin: 24px auto;
  padding: 0 24px;
}

.drafting {
  padding-bottom: 168px; /* alttaki sabit çubuk, uyarı çıkınca da son kartı örtmesin */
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
