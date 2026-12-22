<script setup lang="ts">
import { useRoute } from 'vue-router'
import ScreenHeader from '@/components/ScreenHeader.vue'

const route = useRoute()
</script>

<template>
  <section class="screen">
    <ScreenHeader title="Nothing at this address" />
    <p class="lede">
      <code class="mono">{{ route.fullPath }}</code> is not a screen here. A mistyped address or a link from another
      version ends up here.
    </p>
    <RouterLink to="/" class="btn">Go to Monitor</RouterLink>
  </section>
</template>

<style scoped>
.screen { padding: var(--page-y) var(--page-x) 48px; display: flex; flex-direction: column; gap: 14px; align-items: flex-start; }
.lede { margin: 0; max-width: 65ch; color: var(--muted); font: 400 var(--text-body) / 1.5 var(--font-ui); overflow-wrap: anywhere; }
code { color: var(--ink-2); }
</style>
