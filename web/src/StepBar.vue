<script setup lang="ts">
export type Step = 'Kitle' | 'Metinler' | 'Onay' | 'Gönderim'

/** links: ekranda var olan bölümlerin adresi. */
defineProps<{ active: Step; links: Partial<Record<Step, string>> }>()

const steps: Step[] = ['Kitle', 'Metinler', 'Onay', 'Gönderim']
</script>

<template>
  <header>
    <div class="inner">
      <ol aria-label="Adımlar">
        <li v-for="step in steps" :key="step" :aria-current="step === active ? 'step' : undefined">
          <a v-if="links[step]" :href="links[step]">{{ step }}</a>
          <template v-else>{{ step }}</template>
        </li>
      </ol>
      <a class="button" href="/">Yeni kampanya</a>
    </div>
  </header>
</template>

<style scoped>
header {
  position: sticky;
  top: 0;
  z-index: 1;
  background: var(--page);
  border-bottom: 1px solid var(--line);
}

.inner {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  justify-content: space-between;
  gap: 16px;
  max-width: 1200px;
  margin: auto;
  padding: 12px 24px;
}

ol {
  display: flex;
  padding: 0;
  list-style: none;
}

li {
  padding: 4px 2px;
  color: var(--muted);
  border-bottom: 2px solid transparent;
}

li a {
  color: inherit;
  text-decoration: none;
}

li + li {
  margin-left: 32px;
  position: relative;
}

li + li::before {
  position: absolute;
  top: 14px;
  left: -22px;
  width: 7px;
  height: 7px;
  border: solid var(--muted);
  border-width: 1.5px 1.5px 0 0;
  transform: rotate(45deg);
  content: '';
}

li[aria-current] {
  color: var(--accent);
  font-weight: 600;
  border-color: var(--accent);
}
</style>
