<script setup lang="ts">
import { computed, reactive } from 'vue'
import { blockers } from './approval'
import AudienceCard from './AudienceCard.vue'
import BeforeSending from './BeforeSending.vue'
import BriefCard from './BriefCard.vue'
import PreviewCard from './PreviewCard.vue'
import RecentCampaigns from './RecentCampaigns.vue'
import SaveBar from './SaveBar.vue'
import SendingView from './SendingView.vue'
import { CampaignState } from './state'
import StepBar, { type Step } from './StepBar.vue'
import TextsSection from './TextsSection.vue'

const campaign = reactive(new CampaignState()) as CampaignState
const id = Number(new URLSearchParams(location.search).get('campaign'))
if (id) void campaign.load(id)

const drafting = computed(() => campaign.saved?.status === 'draft')
const step = computed((): Step => {
  if (!campaign.saved) return 'Kitle'
  if (!drafting.value) return 'Gönderim'
  return blockers(campaign).length > 0 ? 'Metinler' : 'Onay'
})
</script>

<template>
  <StepBar :active="step" :links="drafting ? { Kitle: '#kitle', Metinler: '#metinler', Onay: '#onay' } : {}" />
  <main :class="{ drafting }">
    <div v-if="id && !campaign.saved" class="card" role="status">
      <p v-if="campaign.problems.page">{{ campaign.problems.page.message }}</p>
      <p v-else>Kampanya açılıyor…</p>
      <button v-if="campaign.problems.page?.code === 'offline'" type="button" @click="campaign.load(id)">Tekrar dene</button>
    </div>
    <SendingView v-else-if="campaign.saved && !drafting" :campaign="campaign" :saved="campaign.saved" />
    <template v-else>
      <div>
        <BriefCard id="kitle" :campaign="campaign" />
        <RecentCampaigns v-if="!campaign.saved" />
        <template v-if="campaign.saved && campaign.reach">
          <div class="line" aria-hidden="true"></div>
          <AudienceCard :campaign="campaign" :saved="campaign.saved" :reach="campaign.reach" />
          <TextsSection :campaign="campaign" :saved="campaign.saved" />
        </template>
      </div>
      <aside v-if="campaign.saved && campaign.reach" aria-label="Onay">
        <BeforeSending :campaign="campaign" :saved="campaign.saved" :reach="campaign.reach" />
        <PreviewCard v-if="campaign.previews" :campaign="campaign" :previews="campaign.previews" />
      </aside>
    </template>
  </main>
  <SaveBar v-if="drafting && campaign.reach" :campaign="campaign" :reach="campaign.reach" />
</template>

<style scoped>
main {
  max-width: 1200px;
  margin: 24px auto;
  padding: 0 24px;
}

.drafting {
  display: grid;
  grid-template-columns: minmax(0, 1fr) 380px;
  gap: 24px;
  align-items: start;
}

/* Alttaki sabit çubuk, uyarı çıkınca da son kartı örtmesin. */
.drafting > * {
  padding-bottom: 168px;
}

/* Sayfa kayarken yerinde kalır, sığmazsa kendi içinde kayar. */
aside {
  position: sticky;
  top: 80px;
  display: grid;
  gap: 16px;
  max-height: calc(100vh - 80px);
  margin: 0 -14px;
  padding: 0 14px; /* kaydırma çubuğu ve gölge kartların dışında kalsın */
  overflow-y: auto;
}

@media (max-width: 960px) {
  .drafting {
    display: block;
  }

  .drafting > div {
    padding-bottom: 24px;
  }

  aside {
    position: static;
    max-height: none;
  }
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
