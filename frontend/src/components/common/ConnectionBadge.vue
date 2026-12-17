<script setup>
import { Wifi, WifiOff, RefreshCw } from 'lucide-vue-next'

defineProps({
  status: {
    type: String,
    default: 'disconnected',
  },
  dark: {
    type: Boolean,
    default: false,
  },
})
</script>

<template>
  <div
    :class="[
      'inline-flex items-center gap-1.5 px-2.5 py-1 rounded-full text-xs font-medium border whitespace-nowrap',
      status === 'connected'
        ? dark
          ? 'bg-emerald-950/70 text-emerald-300 border-emerald-700/60'
          : 'bg-emerald-50 text-emerald-700 border-emerald-200'
        : status === 'reconnecting'
          ? dark
            ? 'bg-amber-950/70 text-amber-300 border-amber-700/60'
            : 'bg-amber-50 text-amber-700 border-amber-200'
          : dark
            ? 'bg-zinc-800 text-zinc-400 border-zinc-700'
            : 'bg-zinc-100 text-zinc-600 border-zinc-200',
    ]"
  >
    <Wifi v-if="status === 'connected'" class="w-3.5 h-3.5" />
    <RefreshCw v-else-if="status === 'reconnecting'" class="w-3.5 h-3.5 animate-spin" />
    <WifiOff v-else class="w-3.5 h-3.5" />
    <span>
      {{ status === 'connected' ? 'Live Sync' : status === 'reconnecting' ? 'Reconnecting...' : 'Offline' }}
    </span>
  </div>
</template>
