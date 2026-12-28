<script setup lang="ts">
import { computed } from 'vue'
import type { Campaign } from './api'
import type { CampaignState } from './state'
import TextCard from './TextCard.vue'

const { campaign } = defineProps<{ campaign: CampaignState; saved: Campaign }>()

/** İki kanal da boşken ikisi tek düğmeyle yazdırılır. */
const both = computed(() => campaign.selected.length > 1 && !campaign.selected.some((channel) => campaign.hasText(channel)))
</script>

<template>
  <section id="metinler" aria-label="Metinler">
    <p v-if="campaign.briefChanged" class="muted">Brief kaydedilmedi. Metin yazdırmak için önce kitleyi yeniden çıkar.</p>
    <p v-if="campaign.selected.length === 0" class="muted">Metin yazdırmak için en az bir kanal seç.</p>
    <div v-if="both" class="row">
      <p class="muted">Kitle doğruysa metinlere geç. Önce SMS, sonra email yazılır.</p>
      <button type="button" class="primary" :disabled="campaign.busy !== null || campaign.briefChanged" @click="campaign.generate(campaign.selected)">
        Metinleri üret
      </button>
    </div>
    <TextCard v-for="channel in campaign.selected" :key="channel" :campaign="campaign" :saved="saved" :channel="channel" />
  </section>
</template>

<style scoped>
#metinler {
  display: grid;
  gap: 16px;
  margin-top: 32px;
}
</style>
