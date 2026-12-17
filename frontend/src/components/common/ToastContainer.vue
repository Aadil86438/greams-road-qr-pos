<script setup>
import { CheckCircle2, AlertCircle, AlertTriangle, Info, X } from 'lucide-vue-next'
import { useNotifications } from '@/composables/useNotifications'

const { toasts, dismiss } = useNotifications()

const styleMap = {
  success: 'bg-emerald-950 text-emerald-50 border-emerald-700',
  error: 'bg-red-950 text-red-50 border-red-700',
  warning: 'bg-amber-950 text-amber-50 border-amber-700',
  info: 'bg-zinc-900 text-zinc-50 border-zinc-700',
}

const iconMap = {
  success: CheckCircle2,
  error: AlertCircle,
  warning: AlertTriangle,
  info: Info,
}
</script>

<template>
  <div
    class="fixed top-4 right-4 z-[90] flex flex-col gap-2 max-w-[calc(100vw-2rem)] sm:max-w-sm pointer-events-none"
    aria-live="polite"
  >
    <div
      v-for="toast in toasts"
      :key="toast.id"
      :class="[
        'pointer-events-auto flex items-start gap-2.5 rounded-xl border px-3.5 py-3 shadow-lg text-sm font-medium transition-all',
        styleMap[toast.type] || styleMap.info,
      ]"
    >
      <component :is="iconMap[toast.type] || Info" class="w-4 h-4 mt-0.5 shrink-0" />
      <span class="flex-1 leading-snug">{{ toast.message }}</span>
      <button
        type="button"
        @click="dismiss(toast.id)"
        class="p-1 -m-1 opacity-75 hover:opacity-100 rounded-md"
        aria-label="Dismiss notification"
      >
        <X class="w-4 h-4" />
      </button>
    </div>
  </div>
</template>
