<script setup lang="ts">
import { computed } from 'vue'
import ProblemNote from './ProblemNote.vue'
import type { CampaignState } from './state'

const { campaign } = defineProps<{ campaign: CampaignState }>()

const working = computed(() => campaign.busy === 'brief')
const hasText = computed(() => {
  const c = campaign.saved
  return c !== null && c.sms_body + c.email_subject + c.email_body !== ''
})
const button = computed(() => {
  if (working.value) return 'Kitle çıkarılıyor…'
  return campaign.saved ? 'Kitleyi yeniden çıkar' : 'Kitleyi çıkar'
})
</script>

<template>
  <form class="card" @submit.prevent="campaign.submitBrief()">
    <div class="row">
      <h2><label for="brief">Kime ne göndermek istiyorsun?</label></h2>
      <span v-if="campaign.briefChanged" class="unsaved">Kaydedilmedi</span>
    </div>
    <textarea
      id="brief"
      v-model="campaign.brief"
      rows="3"
      :readonly="working"
      placeholder="Örneğin: Son 30 günde sepetine ürün ekleyip alışveriş yapmayan İstanbul'daki kullanıcılara %30 indirim hatırlatması gönder."
    ></textarea>
    <ProblemNote :campaign="campaign" place="brief" />
    <div class="row">
      <p class="muted">
        <template v-if="hasText">Brief değişince kitle yeniden çıkarılır, SMS ve email metni silinir.</template>
        <template v-else-if="campaign.saved">Brief değişince kitle yeniden çıkarılır.</template>
      </p>
      <button
        type="submit"
        :class="{ primary: !campaign.saved }"
        :disabled="campaign.busy !== null || campaign.brief.trim() === '' || (campaign.saved !== null && !campaign.briefChanged)"
      >
        {{ button }}
      </button>
    </div>
  </form>
</template>

<style scoped>
textarea {
  margin-top: 14px;
}

.row + textarea ~ .row {
  margin-top: 14px;
}
</style>
