<script setup lang="ts">
/**
 * Draws the page, or says why it cannot.
 *
 * Without it a page that throws while drawing leaves whatever was on screen,
 * often a "loading…" that never ends, and a page whose code is missing leaves
 * the previous one as if the link had not been clicked. It sits inside the
 * shell, so the nav stays there to leave by. lib/pageLoad.ts clears the
 * problem on the next navigation.
 */
import { onErrorCaptured } from 'vue'
import ScreenHeader from './ScreenHeader.vue'
import { pageProblem, stopsDrawing } from '@/lib/pageLoad'

onErrorCaptured((_err, _instance, info) => {
  if (stopsDrawing(info)) pageProblem.value = 'broken'
  // Not swallowed: it still reaches the console.
})

const reload = () => window.location.reload()
</script>

<template>
  <section v-if="pageProblem" class="screen" role="alert">
    <template v-if="pageProblem === 'missing'">
      <ScreenHeader title="This page did not load" />
      <p class="lede">
        Its code could not be fetched from the server. If Vantage was upgraded or restarted a moment ago, reload in a
        minute; if it keeps happening, the server is not serving its own files.
      </p>
    </template>
    <template v-else>
      <ScreenHeader title="This page stopped working" />
      <p class="lede">
        Something in it failed while drawing, so nothing on it can be trusted. The other screens are not affected. The
        browser console has the error.
      </p>
    </template>
    <button type="button" class="btn" @click="reload">Reload</button>
  </section>
  <slot v-else />
</template>

<style scoped>
.screen { padding: var(--page-y) var(--page-x) 48px; display: flex; flex-direction: column; gap: 14px; align-items: flex-start; }
.lede { margin: 0; max-width: 65ch; color: var(--muted); font: 400 var(--text-body) / 1.5 var(--font-ui); }
</style>
