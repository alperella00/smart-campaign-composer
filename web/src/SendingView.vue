<script setup lang="ts">
import { computed, onMounted, onUnmounted } from 'vue'
import type { Campaign } from './api'
import ChannelProgress from './ChannelProgress.vue'
import SentCard from './SentCard.vue'
import type { CampaignState } from './state'

const { campaign, saved } = defineProps<{ campaign: CampaignState; saved: Campaign }>()

const completed = computed(() => saved.status === 'completed')
const unknown = computed(() => campaign.selected.some((channel) => (campaign.sending?.messages[channel].unknown ?? 0) > 0))
const approvedAt = computed(() =>
  saved.approved_at ? new Date(saved.approved_at).toLocaleString('tr-TR', { dateStyle: 'medium', timeStyle: 'short' }) : '',
)

let timer: number | undefined
let left = false

/** Sonraki istek, öncekinin cevabından 1 saniye sonra gider; yavaş sunucuda istekler birikmez. */
async function poll() {
  await campaign.refresh()
  if (!left && !completed.value) timer = window.setTimeout(poll, 1000)
}

onMounted(() => {
  if (!completed.value) void poll()
})
onUnmounted(() => {
  left = true
  window.clearTimeout(timer)
})
</script>

<template>
  <section class="card" aria-labelledby="sending">
    <div class="row">
      <h2 id="sending" role="status">{{ completed ? 'Tamamlandı' : 'Gönderiliyor' }}</h2>
      <p class="muted">Onay: {{ approvedAt }}</p>
    </div>
    <p v-if="campaign.disconnected" class="notice lost" role="alert">
      Bağlantı koptu, {{ campaign.sending ? 'son bilinen sayılar gösteriliyor' : 'sayılar henüz alınamadı' }}. Kendiliğinden yeniden deneniyor.
    </p>
    <div v-if="campaign.sending" class="channels">
      <ChannelProgress
        v-for="channel in campaign.selected"
        :key="channel"
        :channel="channel"
        :counts="campaign.sending.messages[channel]"
        :pause="campaign.sending.paused[channel]"
      />
    </div>
    <p v-else-if="!campaign.disconnected" class="muted">Sayılar geliyor…</p>
    <div v-if="unknown" class="notice">
      <h3>Sonucu bilinmiyor ne demek?</h3>
      <p>Mesaj provider'a iletildi ama sonucu öğrenilemedi: gitmiş de olabilir, gitmemiş de. Aynı kişiye iki kez gitmesin diye sistem artık yeniden denemez.</p>
    </div>
  </section>
  <SentCard :campaign="campaign" :saved="saved" />
</template>

<style scoped>
.channels {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(280px, 1fr));
  gap: 16px;
  margin-top: 18px;
}

.lost {
  color: var(--error);
  border-color: currentcolor;
}

h3 {
  font-size: 15px;
  font-weight: 600;
}
</style>
