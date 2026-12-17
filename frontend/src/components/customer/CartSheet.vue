<script setup>
import { X, Minus, Plus, Trash2, Pencil, Send, ShoppingBag } from 'lucide-vue-next'
import { formatPaise } from '@/utils/format'

defineProps({
  open: { type: Boolean, default: false },
  cart: { type: Object, required: true },
  loading: { type: Boolean, default: false },
})

defineEmits(['close', 'update-qty', 'edit-item', 'submit-order'])
</script>

<template>
  <div
    v-if="open"
    class="fixed inset-0 z-50 flex items-end sm:items-center justify-center bg-black/50"
    @click.self="$emit('close')"
  >
    <div
      role="dialog"
      aria-modal="true"
      aria-label="Your Table Cart"
      class="w-full sm:max-w-lg bg-white rounded-t-3xl sm:rounded-3xl max-h-[88vh] flex flex-col overflow-hidden shadow-2xl"
    >
      <div class="p-4 sm:p-5 border-b border-zinc-100 flex items-center justify-between">
        <div class="flex items-center gap-2.5">
          <div class="w-9 h-9 rounded-xl bg-amber-100 text-amber-800 flex items-center justify-center">
            <ShoppingBag class="w-4 h-4" />
          </div>
          <div>
            <h3 class="text-base font-bold">Your Cart</h3>
            <p class="text-xs text-zinc-500">{{ cart.itemCount }} item(s) ready to send to kitchen</p>
          </div>
        </div>
        <button
          type="button"
          @click="$emit('close')"
          aria-label="Close cart"
          class="p-2 rounded-full hover:bg-zinc-100 text-zinc-500 min-w-[44px] min-h-[44px] flex items-center justify-center"
        >
          <X class="w-5 h-5" />
        </button>
      </div>

      <div class="p-4 sm:p-5 overflow-y-auto flex-1 space-y-3">
        <div v-if="!cart.items?.length" class="py-10 text-center text-sm text-zinc-500">
          Your cart is empty. Add fresh juices, shakes or quick bites from the menu.
        </div>

        <div
          v-for="ci in cart.items"
          :key="ci.id"
          class="rounded-2xl border border-zinc-200 bg-[#FAF8F5] p-3.5 flex flex-col gap-2"
        >
          <div class="flex items-start justify-between gap-2">
            <div class="min-w-0">
              <div class="flex items-center gap-1.5">
                <span :class="['w-3 h-3 rounded-xs border flex items-center justify-center shrink-0', ci.isVeg ? 'border-emerald-600' : 'border-red-600']">
                  <span :class="['w-1.5 h-1.5 rounded-full', ci.isVeg ? 'bg-emerald-600' : 'bg-red-600']" />
                </span>
                <span class="font-bold text-sm truncate">{{ ci.itemName }}</span>
              </div>
              <div v-if="ci.modifiers?.length" class="text-xs text-zinc-600 mt-1">
                {{ ci.modifiers.map((m) => m.priceDeltaPaise > 0 ? `${m.name} (+${formatPaise(m.priceDeltaPaise)})` : m.name).join(' · ') }}
              </div>
              <div v-if="ci.specialInstructions" class="text-xs italic text-amber-800 mt-1">
                "{{ ci.specialInstructions }}"
              </div>
            </div>
            <div class="text-sm font-bold whitespace-nowrap">
              {{ formatPaise(ci.lineTotalPaise) }}
            </div>
          </div>

          <div class="flex items-center justify-between pt-1">
            <div class="flex items-center gap-1.5">
              <button
                type="button"
                @click="$emit('edit-item', ci)"
                class="inline-flex items-center gap-1 text-xs font-medium text-zinc-600 hover:text-zinc-900 px-2.5 py-1.5 rounded-lg bg-white border border-zinc-200 min-h-[36px]"
              >
                <Pencil class="w-3 h-3" />
                Customize
              </button>
              <button
                type="button"
                @click="$emit('update-qty', ci, 0)"
                aria-label="Remove item"
                class="inline-flex items-center gap-1 text-xs font-medium text-red-600 hover:bg-red-50 px-2.5 py-1.5 rounded-lg min-h-[36px]"
              >
                <Trash2 class="w-3.5 h-3.5" />
              </button>
            </div>

            <div class="inline-flex items-center rounded-xl border border-zinc-200 bg-white">
              <button
                type="button"
                :disabled="loading"
                @click="$emit('update-qty', ci, ci.quantity - 1)"
                aria-label="Decrease quantity"
                class="w-9 h-9 flex items-center justify-center text-zinc-700 hover:bg-zinc-50 rounded-l-xl"
              >
                <Minus class="w-3.5 h-3.5" />
              </button>
              <span class="w-7 text-center text-xs font-bold">{{ ci.quantity }}</span>
              <button
                type="button"
                :disabled="loading"
                @click="$emit('update-qty', ci, ci.quantity + 1)"
                aria-label="Increase quantity"
                class="w-9 h-9 flex items-center justify-center text-zinc-700 hover:bg-zinc-50 rounded-r-xl"
              >
                <Plus class="w-3.5 h-3.5" />
              </button>
            </div>
          </div>
        </div>
      </div>

      <div v-if="cart.items?.length" class="p-4 sm:p-5 border-t border-zinc-200 bg-white pb-safe space-y-3">
        <div class="flex items-center justify-between text-sm">
          <span class="text-zinc-600">Cart Subtotal (excl. GST)</span>
          <span class="text-lg font-bold">{{ formatPaise(cart.subtotalPaise) }}</span>
        </div>
        <button
          type="button"
          :disabled="loading"
          @click="$emit('submit-order')"
          class="w-full rounded-xl bg-[#10B981] hover:bg-emerald-600 disabled:opacity-60 text-white font-bold text-sm py-3.5 px-4 min-h-[48px] flex items-center justify-center gap-2 transition shadow-sm"
        >
          <Send class="w-4 h-4" />
          <span>{{ loading ? 'Sending to Kitchen...' : 'Place Order to Kitchen' }}</span>
        </button>
      </div>
    </div>
  </div>
</template>
