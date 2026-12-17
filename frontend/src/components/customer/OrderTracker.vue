<script setup>
import { onMounted, onUnmounted, ref } from 'vue'
import { Clock, ChefHat, XCircle } from 'lucide-vue-next'
import { formatElapsed, formatPaise, formatTime } from '@/utils/format'

defineProps({
  orders: { type: Array, default: () => [] },
  tableNumber: { type: Number, required: true },
})

const nowMs = ref(Date.now())
let timer = null

onMounted(() => {
  timer = setInterval(() => {
    nowMs.value = Date.now()
  }, 1000)
})

onUnmounted(() => {
  clearInterval(timer)
})

function badgeStyle(status) {
  if (status === 'CANCELLED') return 'bg-red-100 text-red-900 border-red-200'
  return 'bg-emerald-100 text-emerald-900 border-emerald-200'
}

function stageLabel(status) {
  if (status === 'CANCELLED') return 'Cancelled'
  return 'Order Received in Kitchen'
}
</script>

<template>
  <div class="space-y-4">
    <div v-if="!orders.length" class="rounded-3xl bg-white border border-zinc-200 p-8 text-center">
      <div class="text-sm font-semibold text-zinc-700">No orders placed yet</div>
      <p class="text-xs text-zinc-500 mt-1">
        Browse the menu and send your first order to the kitchen.
      </p>
    </div>

    <div
      v-for="order in orders"
      :key="order.id"
      class="rounded-3xl bg-white border border-zinc-200 p-4 sm:p-5 shadow-xs space-y-3"
    >
      <div class="flex flex-wrap items-center justify-between gap-2">
        <div>
          <div class="flex items-center gap-2">
            <span class="text-base font-bold">Order #{{ order.orderNumber }}</span>
            <span class="text-[11px] font-semibold px-2 py-0.5 rounded-full bg-zinc-100 text-zinc-700">
              Round {{ order.roundNumber }} · Table {{ tableNumber }}
            </span>
          </div>
          <div class="text-xs text-zinc-500 mt-0.5 flex items-center gap-2">
            <span>{{ formatTime(order.createdAt) }}</span>
            <span v-if="order.status !== 'CANCELLED'" class="inline-flex items-center gap-1 font-medium text-zinc-700">
              <Clock class="w-3 h-3" />
              {{ formatElapsed(order.createdAt, nowMs) }}
            </span>
          </div>
        </div>

        <span :class="['inline-flex items-center gap-1.5 text-xs font-bold px-3 py-1 rounded-full border', badgeStyle(order.status)]">
          <XCircle v-if="order.status === 'CANCELLED'" class="w-3.5 h-3.5" />
          <ChefHat v-else class="w-3.5 h-3.5" />
          {{ stageLabel(order.status) }}
        </span>
      </div>

      <div v-if="order.status === 'CANCELLED'" class="rounded-xl bg-red-50 border border-red-200 p-3 text-xs text-red-800">
        Cancelled: {{ order.cancelReason || 'Cancelled by staff' }}
      </div>

      <!-- Ordered Items -->
      <div class="divide-y divide-zinc-100 border-t border-zinc-100 pt-2">
        <div
          v-for="it in order.items"
          :key="it.id"
          :class="['py-2.5 flex items-start justify-between gap-2 text-sm', it.status === 'CANCELLED' ? 'opacity-50 line-through' : '']"
        >
          <div class="min-w-0">
            <div class="font-medium">
              <span class="font-bold">{{ it.quantity }} ×</span> {{ it.itemName }}
            </div>
            <div v-if="it.modifiers?.length" class="text-xs text-zinc-500 mt-0.5">
              {{ it.modifiers.map((m) => m.name).join(', ') }}
            </div>
            <div v-if="it.specialInstructions" class="text-xs italic text-amber-800 mt-0.5">
              Note: {{ it.specialInstructions }}
            </div>
            <div v-if="it.status === 'CANCELLED'" class="text-xs text-red-600 no-underline">
              Cancelled: {{ it.cancelReason }}
            </div>
          </div>
          <div class="font-semibold text-zinc-900 whitespace-nowrap">
            {{ formatPaise(it.lineSubtotalPaise) }}
          </div>
        </div>
      </div>
    </div>
  </div>
</template>
