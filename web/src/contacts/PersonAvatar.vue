<script setup lang="ts">
import { computed } from 'vue'
import { initials } from './text'

// Initials only. A picture from an address that a visitor chose would tell them who
// looks at it.
const props = defineProps<{ name: string }>()
const letters = computed(() => initials(props.name))
</script>

<template>
  <span aria-hidden="true" class="inline-flex size-11 shrink-0 items-center justify-center rounded-full bg-tag font-bold">{{ letters }}</span>
</template>
