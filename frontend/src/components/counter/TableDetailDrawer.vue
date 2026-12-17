<script setup>
import { ref } from 'vue'
import {
  X,
  Banknote,
  PlusCircle,
  Ban,
  Receipt,
  ShieldAlert,
} from 'lucide-vue-next'
import { api } from '@/api/client'
import { useNotifications } from '@/composables/useNotifications'
import { formatDateTime, formatPaise, formatTime } from '@/utils/format'

const props = defineProps({
  open: { type: Boolean, default: false },
  detail: { type: Object, default: null },
  loading: { type: Boolean, default: false },
  userRole: { type: String, default: '' },
})

const emit = defineEmits([
  'close',
  'refresh',
  'serve-order',
  'confirm-cash',
  'close-paid',
  'mark-ready',
  'force-close',
  'open-walkin',
])

const notify = useNotifications()

const cashConfirmOpen = ref(false)
const forceCloseOpen = ref(false)
const forceReason = ref('')

const voidItemTarget = ref(null)
const voidReason = ref('')
const markOutOfStock = ref(false)
const busy = ref(false)

async function handleGenerateBill(requestCash = false) {
  if (!props.detail?.summary?.table?.id) return
  busy.value = true
  try {
    await api.generateStaffBill(props.detail.summary.table.id, requestCash)
    notify.success('Counter bill generated')
    emit('refresh')
  } catch (err) {
    notify.error(err.message)
  } finally {
    busy.value = false
  }
}

async function submitVoidItem() {
  if (!voidItemTarget.value || voidReason.value.trim().length < 3) return
  busy.value = true
  try {
    await api.cancelOrderItem(voidItemTarget.value.id, {
      reason: voidReason.value.trim(),
      markOutOfStock: markOutOfStock.value,
    })
    notify.success('Item cancelled and bill recalculated')
    voidItemTarget.value = null
    voidReason.value = ''
    markOutOfStock.value = false
    emit('refresh')
  } catch (err) {
    notify.error(err.message)
  } finally {
    busy.value = false
  }
}

function submitForceClose() {
  if (!props.detail?.summary?.table?.id || forceReason.value.trim().length < 3) return
  emit('force-close', props.detail.summary.table.id, forceReason.value.trim())
  forceCloseOpen.value = false
  forceReason.value = ''
}
</script>

<template>
  <div v-if="open && detail" class="fixed inset-0 z-40 flex justify-end bg-black/45" @click.self="$emit('close')">
    <div class="w-full max-w-xl bg-white h-full shadow-2xl flex flex-col overflow-hidden">
      <!-- Header -->
      <div class="p-4 sm:p-5 border-b border-zinc-200 flex items-center justify-between gap-3 bg-[#FAF8F5]">
        <div>
          <div class="flex items-center gap-2">
            <h2 class="text-lg font-extrabold">
              Table {{ detail.summary.table.tableNumber }}
            </h2>
            <span class="text-xs font-bold px-2.5 py-0.5 rounded-full bg-zinc-900 text-amber-400">
              {{ detail.summary.floorStatus.replace(/_/g, ' ') }}
            </span>
          </div>
          <p class="text-xs text-zinc-500 mt-0.5">{{ detail.summary.table.label }}</p>
        </div>
        <button type="button" @click="$emit('close')" aria-label="Close drawer" class="p-2 rounded-full hover:bg-zinc-200/60">
          <X class="w-5 h-5" />
        </button>
      </div>

      <!-- Body -->
      <div class="flex-1 overflow-y-auto p-4 sm:p-5 space-y-5">
        <!-- Quick Actions -->
        <div class="flex flex-wrap gap-2">
          <button
            v-if="!detail.summary.session || detail.summary.session.status === 'ACTIVE'"
            type="button"
            @click="$emit('open-walkin', detail.summary.table)"
            class="inline-flex items-center gap-1.5 rounded-xl bg-[#18181B] hover:bg-zinc-800 text-white text-xs font-bold px-3.5 py-2.5 min-h-[42px]"
          >
            <PlusCircle class="w-4 h-4" />
            Walk-In / Manual Order
          </button>

          <button
            v-if="detail.summary.session && detail.summary.session.status === 'ACTIVE' && detail.orders.some((o) => o.status !== 'CANCELLED')"
            type="button"
            :disabled="busy"
            @click="handleGenerateBill(false)"
            class="inline-flex items-center gap-1.5 rounded-xl border border-zinc-300 bg-white hover:bg-zinc-50 text-zinc-900 text-xs font-bold px-3.5 py-2.5 min-h-[42px]"
          >
            <Receipt class="w-4 h-4" />
            Generate Counter Bill
          </button>
        </div>

        <!-- Bill & Cash Settlement Card -->
        <section v-if="detail.bill" class="rounded-2xl border border-zinc-200 p-4 space-y-3 bg-[#FAF8F5]">
          <div class="flex items-center justify-between">
            <div>
              <div class="text-xs font-bold uppercase tracking-wider text-zinc-500">
                Bill #{{ detail.bill.billNumber }}
              </div>
              <div class="text-xl font-extrabold mt-0.5">{{ formatPaise(detail.bill.grandTotalPaise) }}</div>
            </div>
            <span
              :class="[
                'text-xs font-bold px-3 py-1 rounded-full',
                detail.bill.status === 'PAID'
                  ? 'bg-emerald-100 text-emerald-900'
                  : detail.bill.status === 'AWAITING_CASH'
                    ? 'bg-amber-200 text-amber-950'
                    : 'bg-sky-100 text-sky-900',
              ]"
            >
              {{ detail.bill.status.replace(/_/g, ' ') }}
            </span>
          </div>

          <div class="text-xs text-zinc-600 flex justify-between">
            <span>Subtotal: {{ formatPaise(detail.bill.subtotalPaise) }}</span>
            <span>Tax (GST): {{ formatPaise(detail.bill.taxPaise) }}</span>
          </div>

          <div v-if="detail.bill.status === 'PAID'" class="text-xs font-semibold text-emerald-800 bg-emerald-50 border border-emerald-200 rounded-xl p-2.5">
            Paid via {{ detail.bill.paidMethod }} · Ref: <span class="font-mono">{{ detail.bill.paidReference }}</span>
          </div>

          <button
            v-if="detail.bill.status === 'AWAITING_CASH'"
            type="button"
            @click="cashConfirmOpen = true"
            class="w-full rounded-xl bg-amber-500 hover:bg-amber-400 text-zinc-950 font-extrabold text-sm py-3 min-h-[46px] flex items-center justify-center gap-2 shadow-xs"
          >
            <Banknote class="w-4 h-4" />
            Mark Cash Received ({{ formatPaise(detail.bill.grandTotalPaise) }})
          </button>

          <!-- Payment Attempts History -->
          <div v-if="detail.bill.paymentAttempts?.length" class="pt-2 border-t border-zinc-200 space-y-1">
            <div class="text-[11px] font-bold uppercase text-zinc-500">Payment Attempts</div>
            <div v-for="pa in detail.bill.paymentAttempts" :key="pa.id" class="text-xs flex justify-between text-zinc-600">
              <span>{{ pa.method }} · {{ pa.status }}</span>
              <span class="font-mono">{{ pa.transactionRef || pa.failureReason || formatTime(pa.createdAt) }}</span>
            </div>
          </div>
        </section>

        <!-- Order Rounds -->
        <section class="space-y-3">
          <div class="text-xs font-bold uppercase tracking-wider text-zinc-500">
            Order Rounds ({{ detail.orders.length }})
          </div>
          <div v-if="!detail.orders.length" class="text-sm text-zinc-500 rounded-2xl border border-zinc-200 p-5 text-center">
            No orders submitted yet for this table.
          </div>

          <div v-for="ord in detail.orders" :key="ord.id" class="rounded-2xl border border-zinc-200 p-4 space-y-3">
            <div class="flex items-center justify-between gap-2">
              <div>
                <div class="text-sm font-bold">
                  Order #{{ ord.orderNumber }} · Round {{ ord.roundNumber }}
                  <span class="text-xs font-normal text-zinc-500">({{ ord.source }})</span>
                </div>
                <div class="text-xs text-zinc-500">{{ formatDateTime(ord.createdAt) }}</div>
              </div>
              <div class="flex items-center gap-2">
                <span class="text-xs font-bold px-2.5 py-1 rounded-full bg-zinc-100 text-zinc-800">
                  {{ ord.status === 'CANCELLED' ? 'Cancelled' : 'Received in Kitchen' }}
                </span>
              </div>
            </div>

            <div class="divide-y divide-zinc-100 text-sm">
              <div v-for="it in ord.items" :key="it.id" class="py-2 flex items-start justify-between gap-2">
                <div :class="it.status === 'CANCELLED' ? 'opacity-50 line-through' : ''">
                  <div class="font-medium">{{ it.quantity }} × {{ it.itemName }}</div>
                  <div v-if="it.modifiers?.length" class="text-xs text-zinc-500">
                    {{ it.modifiers.map((m) => m.name).join(', ') }}
                  </div>
                  <div v-if="it.status === 'CANCELLED'" class="text-xs text-red-600 no-underline">
                    Cancelled: {{ it.cancelReason }}
                  </div>
                </div>
                <div class="flex items-center gap-2">
                  <span class="text-xs font-bold">{{ formatPaise(it.lineSubtotalPaise) }}</span>
                  <button
                    v-if="it.status === 'ACTIVE' && ord.status !== 'CANCELLED' && (!detail.bill || detail.bill.status === 'GENERATED')"
                    type="button"
                    @click="voidItemTarget = it"
                    title="Cancel item"
                    aria-label="Cancel item"
                    class="p-1.5 rounded-lg text-red-600 hover:bg-red-50"
                  >
                    <Ban class="w-3.5 h-3.5" />
                  </button>
                </div>
              </div>
            </div>
          </div>
        </section>

        <!-- Protected Force-Close Action -->
        <section v-if="detail.summary.session" class="pt-3 border-t border-zinc-200">
          <button
            v-if="['MANAGER', 'ADMIN'].includes(userRole)"
            type="button"
            @click="forceCloseOpen = true"
            class="inline-flex items-center gap-1.5 text-xs font-bold text-red-700 hover:text-red-800 px-3 py-2 rounded-xl border border-red-200 bg-red-50"
          >
            <ShieldAlert class="w-4 h-4" />
            Force-Close Abandoned / Active Session
          </button>
          <p v-else class="text-[11px] text-zinc-500">
            Force-closing an unpaid session requires Manager or Admin role.
          </p>
        </section>
      </div>
    </div>

    <!-- Confirm Cash Dialog -->
    <div v-if="cashConfirmOpen" class="fixed inset-0 z-50 flex items-center justify-center bg-black/55 p-4">
      <div class="w-full max-w-sm bg-white rounded-3xl p-6 space-y-4 shadow-2xl">
        <h3 class="text-lg font-bold">Confirm Cash Collection</h3>
        <p class="text-sm text-zinc-600">
          Confirm you have received <strong>{{ formatPaise(detail.bill.grandTotalPaise) }}</strong> in cash for
          <strong>Bill #{{ detail.bill.billNumber }}</strong> (Table {{ detail.summary.table.tableNumber }})?
        </p>
        <div class="flex gap-2.5">
          <button type="button" @click="cashConfirmOpen = false" class="flex-1 rounded-xl border border-zinc-200 py-3 text-sm font-semibold">Cancel</button>
          <button
            type="button"
            @click="$emit('confirm-cash', detail.bill.id); cashConfirmOpen = false"
            class="flex-1 rounded-xl bg-emerald-600 hover:bg-emerald-500 text-white py-3 text-sm font-bold"
          >
            Confirm Cash Paid
          </button>
        </div>
      </div>
    </div>

    <!-- Cancel / Void Item Modal -->
    <div v-if="voidItemTarget" class="fixed inset-0 z-50 flex items-center justify-center bg-black/55 p-4">
      <div class="w-full max-w-sm bg-white rounded-3xl p-6 space-y-4 shadow-2xl">
        <h3 class="text-lg font-bold">Cancel Order Item</h3>
        <p class="text-sm text-zinc-600">
          Cancelling <strong>{{ voidItemTarget.quantity }} × {{ voidItemTarget.itemName }}</strong> will notify the kitchen and recalculate any unpaid bill.
        </p>
        <div>
          <label class="block text-xs font-bold uppercase text-zinc-500 mb-1">Reason (Required)</label>
          <input
            v-model="voidReason"
            type="text"
            placeholder="E.g., Ingredient out of stock, customer changed mind"
            class="w-full rounded-xl border border-zinc-200 px-3 py-2.5 text-sm"
          />
        </div>
        <label class="flex items-center gap-2 text-xs font-medium text-zinc-700">
          <input v-model="markOutOfStock" type="checkbox" class="rounded" />
          Also mark this menu item Out of Stock
        </label>
        <div class="flex gap-2.5">
          <button type="button" @click="voidItemTarget = null" class="flex-1 rounded-xl border border-zinc-200 py-3 text-sm font-semibold">Back</button>
          <button
            type="button"
            :disabled="voidReason.trim().length < 3 || busy"
            @click="submitVoidItem"
            class="flex-1 rounded-xl bg-red-600 hover:bg-red-500 disabled:bg-zinc-300 text-white py-3 text-sm font-bold"
          >
            Confirm Cancel
          </button>
        </div>
      </div>
    </div>

    <!-- Force Close Modal -->
    <div v-if="forceCloseOpen" class="fixed inset-0 z-50 flex items-center justify-center bg-black/55 p-4">
      <div class="w-full max-w-sm bg-white rounded-3xl p-6 space-y-4 shadow-2xl">
        <h3 class="text-lg font-bold text-red-700">Force-Close Table {{ detail.summary.table.tableNumber }}</h3>
        <p class="text-sm text-zinc-600">
          This closes the session, voids any unpaid bill, and logs the action in the audit trail.
        </p>
        <div>
          <label class="block text-xs font-bold uppercase text-zinc-500 mb-1">Mandatory Reason</label>
          <input
            v-model="forceReason"
            type="text"
            placeholder="E.g., Guest left without ordering / duplicate session"
            class="w-full rounded-xl border border-zinc-200 px-3 py-2.5 text-sm"
          />
        </div>
        <div class="flex gap-2.5">
          <button type="button" @click="forceCloseOpen = false" class="flex-1 rounded-xl border border-zinc-200 py-3 text-sm font-semibold">Cancel</button>
          <button
            type="button"
            :disabled="forceReason.trim().length < 3"
            @click="submitForceClose"
            class="flex-1 rounded-xl bg-red-600 hover:bg-red-500 disabled:bg-zinc-300 text-white py-3 text-sm font-bold"
          >
            Force Close
          </button>
        </div>
      </div>
    </div>
  </div>
</template>
