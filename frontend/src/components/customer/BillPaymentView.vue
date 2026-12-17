<script setup>
import { computed, ref } from 'vue'
import {
  Receipt,
  CreditCard,
  Banknote,
  CheckCircle2,
  ArrowLeft,
  ShieldCheck,
  AlertCircle,
  Lock,
  Smartphone,
  QrCode,
  Delete,
  Loader2,
} from 'lucide-vue-next'
import { formatDateTime, formatPaise, playSuccessChime } from '@/utils/format'

const props = defineProps({
  bill: { type: Object, required: true },
  tableNumber: { type: Number, required: true },
  branchName: { type: String, default: 'Fruit Shop on Greams Road' },
  loading: { type: Boolean, default: false },
  onPayOnline: { type: Function, required: true },
  onSelectCash: { type: Function, required: true },
  onSwitchOnline: { type: Function, required: true },
  onReopenMenu: { type: Function, required: true },
})

const methods = [
  { id: 'GPAY', label: 'Google Pay', sub: 'Demo UPI App', icon: Smartphone },
  { id: 'PHONEPE', label: 'PhonePe', sub: 'Demo UPI App', icon: Smartphone },
  { id: 'PAYTM', label: 'Paytm', sub: 'Demo UPI Wallet', icon: Smartphone },
  { id: 'UPI_QR', label: 'UPI QR', sub: 'Simulated Scan', icon: QrCode },
  { id: 'CARD_DEMO', label: 'Card (Demo)', sub: 'Simulated Card', icon: CreditCard },
]

const payModalOpen = ref(false)
const payStep = ref('summary') // summary | pin | processing
const selectedMethod = ref('GPAY')
const pin = ref('')
const pinError = ref('')
const processingStage = ref(0)

const stages = [
  'Connecting securely to payment simulator...',
  'Verifying demo payment PIN...',
  'Processing the exact bill amount...',
  'Confirming successful demo settlement...',
]

const selectedMethodLabel = computed(() => {
  return methods.find((m) => m.id === selectedMethod.value)?.label || selectedMethod.value
})

function openPaySheet(methodId) {
  selectedMethod.value = methodId
  payStep.value = 'summary'
  pin.value = ''
  pinError.value = ''
  payModalOpen.value = true
}

function appendDigit(d) {
  if (pin.value.length < 4) {
    pin.value += String(d)
  }
}

function sleep(ms) {
  return new Promise((resolve) => setTimeout(resolve, ms))
}

async function submitPaymentPin() {
  if (pin.value.length !== 4 || payStep.value === 'processing') return
  pinError.value = ''
  payStep.value = 'processing'
  processingStage.value = 0

  const stageTimer = setInterval(() => {
    if (processingStage.value < stages.length - 1) {
      processingStage.value += 1
    }
  }, 550)

  const minWait = sleep(2200)
  try {
    await props.onPayOnline(selectedMethod.value, pin.value)
    await minWait
    clearInterval(stageTimer)
    processingStage.value = stages.length - 1
    payModalOpen.value = false
    playSuccessChime()
  } catch (err) {
    clearInterval(stageTimer)
    payStep.value = 'pin'
    pin.value = ''
    pinError.value = err.message || 'Payment verification failed'
  }
}
</script>

<template>
  <div class="space-y-4">
    <!-- PAID Digital Receipt -->
    <div
      v-if="bill.status === 'PAID'"
      class="rounded-3xl bg-emerald-600 text-white p-6 shadow-md space-y-4"
    >
      <div class="flex items-center gap-3">
        <div class="w-12 h-12 rounded-2xl bg-white/20 flex items-center justify-center shrink-0">
          <CheckCircle2 class="w-7 h-7" />
        </div>
        <div>
          <div class="text-xs uppercase tracking-widest text-emerald-100 font-semibold">
            Payment Confirmed
          </div>
          <h2 class="text-xl font-bold">Thank you for dining with us!</h2>
        </div>
      </div>

      <div class="rounded-2xl bg-white/15 backdrop-blur-xs p-4 text-sm space-y-2">
        <div class="flex justify-between">
          <span class="text-emerald-100">Bill Number</span>
          <span class="font-bold">#{{ bill.billNumber }}</span>
        </div>
        <div class="flex justify-between">
          <span class="text-emerald-100">Amount Paid</span>
          <span class="font-bold text-lg">{{ formatPaise(bill.grandTotalPaise) }}</span>
        </div>
        <div class="flex justify-between">
          <span class="text-emerald-100">Payment Method</span>
          <span class="font-semibold">
            {{ bill.paidMethod === 'CASH' ? 'CASH (Counter)' : `${bill.paidMethod} (Demo Simulator)` }}
          </span>
        </div>
        <div class="flex justify-between items-center pt-1 border-t border-white/20">
          <span class="text-emerald-100 text-xs">
            {{ bill.paidMethod === 'CASH' ? 'Counter Receipt Ref' : 'Simulated Transaction Ref' }}
          </span>
          <span class="font-mono font-bold text-xs bg-white/20 px-2 py-1 rounded-lg">
            {{ bill.paidReference }}
          </span>
        </div>
        <div v-if="bill.paidAt" class="text-[11px] text-emerald-100 text-right">
          Settled at {{ formatDateTime(bill.paidAt) }}
        </div>
      </div>

      <p v-if="bill.paidMethod !== 'CASH'" class="text-[11px] text-emerald-100 text-center">
        DEMO PAYMENT RECEIPT — No real money was transferred.
      </p>
    </div>

    <!-- AWAITING CASH High-Contrast Card -->
    <div
      v-else-if="bill.status === 'AWAITING_CASH'"
      class="rounded-3xl bg-amber-500 text-zinc-950 p-6 shadow-md space-y-4"
    >
      <div class="flex items-start gap-3">
        <div class="w-11 h-11 rounded-2xl bg-zinc-950/15 flex items-center justify-center shrink-0">
          <Banknote class="w-6 h-6" />
        </div>
        <div>
          <div class="text-xs font-bold uppercase tracking-wider opacity-80">Awaiting Cash at Counter</div>
          <h2 class="text-2xl font-extrabold mt-0.5">
            Please pay {{ formatPaise(bill.grandTotalPaise) }} at the cash counter.
          </h2>
          <p class="text-base font-bold mt-1">Show Bill #{{ bill.billNumber }}</p>
        </div>
      </div>

      <p class="text-xs font-medium bg-white/40 rounded-xl p-3">
        This screen will automatically update to your digital paid receipt as soon as the cashier marks cash received.
      </p>

      <button
        type="button"
        :disabled="loading"
        @click="onSwitchOnline"
        class="w-full rounded-xl bg-[#18181B] hover:bg-zinc-800 text-white font-semibold text-sm py-3 min-h-[46px] transition"
      >
        Switch to Online Payment
      </button>
    </div>

    <!-- Itemised Bill Summary -->
    <div class="rounded-3xl bg-white border border-zinc-200 p-5 shadow-xs space-y-4">
      <div class="flex items-center justify-between border-b border-zinc-100 pb-3">
        <div class="flex items-center gap-2">
          <Receipt class="w-5 h-5 text-zinc-700" />
          <div>
            <h3 class="text-base font-bold">Bill #{{ bill.billNumber }} · Table {{ tableNumber }}</h3>
            <p class="text-xs text-zinc-500">{{ branchName }}</p>
          </div>
        </div>
        <span class="text-xs font-bold px-2.5 py-1 rounded-full bg-zinc-100 text-zinc-700">
          {{ bill.status.replace(/_/g, ' ') }}
        </span>
      </div>

      <div class="divide-y divide-zinc-100 text-sm">
        <div v-for="bi in bill.items" :key="bi.id" class="py-2.5 flex items-start justify-between gap-2">
          <div class="min-w-0">
            <div class="font-medium">
              <span class="font-bold">{{ bi.quantity }} ×</span> {{ bi.itemName }}
            </div>
            <div v-if="bi.modifiersSummary" class="text-xs text-zinc-500">{{ bi.modifiersSummary }}</div>
          </div>
          <div class="font-semibold whitespace-nowrap">{{ formatPaise(bi.lineSubtotalPaise) }}</div>
        </div>
      </div>

      <div class="border-t border-zinc-200 pt-3 space-y-1.5 text-sm">
        <div class="flex justify-between text-zinc-600">
          <span>Subtotal</span>
          <span>{{ formatPaise(bill.subtotalPaise) }}</span>
        </div>
        <div v-if="bill.serviceChargePaise > 0" class="flex justify-between text-zinc-600">
          <span>Service Charge</span>
          <span>{{ formatPaise(bill.serviceChargePaise) }}</span>
        </div>
        <div class="flex justify-between text-zinc-600">
          <span>GST (5%)</span>
          <span>{{ formatPaise(bill.taxPaise) }}</span>
        </div>
        <div class="flex justify-between text-lg font-extrabold pt-2 border-t border-zinc-100">
          <span>Grand Total</span>
          <span>{{ formatPaise(bill.grandTotalPaise) }}</span>
        </div>
      </div>

      <!-- Reopen Menu Safeguard -->
      <div v-if="bill.status === 'GENERATED'" class="pt-1 text-center">
        <button
          type="button"
          :disabled="loading"
          @click="onReopenMenu"
          class="inline-flex items-center gap-1.5 text-xs font-semibold text-zinc-600 hover:text-zinc-950 underline underline-offset-2 min-h-[36px]"
        >
          <ArrowLeft class="w-3.5 h-3.5" />
          Need to add more items? Reopen Menu
        </button>
      </div>
    </div>

    <!-- Payment Options (only when GENERATED) -->
    <div v-if="bill.status === 'GENERATED'" class="rounded-3xl bg-white border border-zinc-200 p-5 shadow-xs space-y-4">
      <div class="flex items-center justify-between gap-2">
        <h3 class="text-base font-bold">Pay Now (Simulated Demo)</h3>
        <span class="text-[11px] font-semibold px-2 py-0.5 rounded-full bg-amber-100 text-amber-800">
          Demo Only
        </span>
      </div>

      <div class="rounded-xl bg-[#FAF8F5] border border-zinc-200 px-3 py-2 text-xs text-zinc-600 flex items-center gap-2">
        <ShieldCheck class="w-4 h-4 text-emerald-600 shrink-0" />
        <span>DEMO PAYMENT — No real money will be transferred.</span>
      </div>

      <div class="grid grid-cols-2 sm:grid-cols-3 gap-2.5">
        <button
          v-for="m in methods"
          :key="m.id"
          type="button"
          @click="openPaySheet(m.id)"
          class="rounded-2xl border border-zinc-200 bg-[#FAF8F5] hover:border-zinc-900 hover:bg-amber-50/50 p-3.5 text-left transition min-h-[68px] flex flex-col justify-between"
        >
          <component :is="m.icon" class="w-4 h-4 text-zinc-700" />
          <div class="mt-2">
            <div class="text-xs font-bold">{{ m.label }}</div>
            <div class="text-[10px] text-zinc-500">{{ m.sub }}</div>
          </div>
        </button>
      </div>

      <div class="relative flex items-center py-1">
        <div class="flex-grow border-t border-zinc-200" />
        <span class="mx-3 text-xs font-medium text-zinc-400">or</span>
        <div class="flex-grow border-t border-zinc-200" />
      </div>

      <button
        type="button"
        :disabled="loading"
        @click="onSelectCash"
        class="w-full rounded-xl border-2 border-zinc-900 bg-white hover:bg-zinc-50 text-zinc-900 font-bold text-sm py-3.5 px-4 min-h-[48px] flex items-center justify-center gap-2 transition"
      >
        <Banknote class="w-4 h-4" />
        <span>Pay Cash at Counter</span>
      </button>
    </div>

    <!-- Simulated Payment Modal -->
    <div
      v-if="payModalOpen"
      class="fixed inset-0 z-50 flex items-end sm:items-center justify-center bg-black/55"
      @click.self="payStep !== 'processing' && (payModalOpen = false)"
    >
      <div
        role="dialog"
        aria-modal="true"
        aria-label="Demo Payment Simulator"
        class="w-full sm:max-w-md bg-white rounded-t-3xl sm:rounded-3xl p-5 sm:p-6 shadow-2xl space-y-4 pb-safe"
      >
        <div class="flex items-center justify-between border-b border-zinc-100 pb-3">
          <div>
            <div class="text-[11px] font-bold uppercase tracking-wider text-amber-600">
              DEMO PAYMENT — No real money transferred
            </div>
            <h3 class="text-base font-bold mt-0.5">Fruit Shop on Greams Road</h3>
          </div>
          <button
            v-if="payStep !== 'processing'"
            type="button"
            @click="payModalOpen = false"
            class="text-xs font-semibold text-zinc-500 hover:text-zinc-900 px-2 py-1"
          >
            Cancel
          </button>
        </div>

        <!-- Step 1: Summary -->
        <div v-if="payStep === 'summary'" class="space-y-4">
          <div class="rounded-2xl bg-[#FAF8F5] border border-zinc-200 p-4 space-y-2 text-sm">
            <div class="flex justify-between">
              <span class="text-zinc-500">Bill Number</span>
              <span class="font-bold">#{{ bill.billNumber }}</span>
            </div>
            <div class="flex justify-between">
              <span class="text-zinc-500">Payment Method</span>
              <span class="font-semibold">{{ selectedMethodLabel }}</span>
            </div>
            <div class="flex justify-between items-center pt-2 border-t border-zinc-200">
              <span class="text-zinc-700 font-medium">Exact Bill Amount</span>
              <span class="text-xl font-extrabold">{{ formatPaise(bill.grandTotalPaise) }}</span>
            </div>
          </div>

          <button
            type="button"
            @click="payStep = 'pin'"
            class="w-full rounded-xl bg-[#10B981] hover:bg-emerald-600 text-white font-bold text-sm py-3.5 min-h-[48px] transition"
          >
            Continue to Verification
          </button>
        </div>

        <!-- Step 2: PIN Verification -->
        <div v-else-if="payStep === 'pin'" class="space-y-4">
          <div class="flex items-center gap-2 text-sm font-semibold">
            <Lock class="w-4 h-4 text-zinc-700" />
            <span>Enter Simulated Verification PIN</span>
          </div>

          <div class="rounded-xl bg-amber-50 border border-amber-200 px-3 py-2 text-xs text-amber-900">
            Demo verification PIN is <strong class="font-mono">1101</strong>. Enter any other PIN to test failure handling.
          </div>

          <div class="flex justify-center gap-3">
            <div
              v-for="idx in 4"
              :key="idx"
              :class="[
                'w-12 h-14 rounded-2xl border-2 flex items-center justify-center text-2xl font-bold',
                pin.length >= idx ? 'border-zinc-900 bg-zinc-900 text-white' : 'border-zinc-200 bg-[#FAF8F5]',
              ]"
            >
              {{ pin.length >= idx ? '•' : '' }}
            </div>
          </div>

          <div class="text-center">
            <input
              v-model="pin"
              type="password"
              inputmode="numeric"
              maxlength="4"
              aria-label="4-digit Demo Payment PIN"
              placeholder="Enter 4-digit PIN"
              class="w-44 text-center text-xs rounded-lg border border-zinc-200 px-2.5 py-1.5"
              @keyup.enter="submitPaymentPin"
            />
          </div>

          <div v-if="pinError" class="rounded-xl bg-red-50 border border-red-200 p-3 text-xs text-red-800 flex items-start gap-2">
            <AlertCircle class="w-4 h-4 shrink-0 mt-0.5 text-red-600" />
            <span>{{ pinError }}</span>
          </div>

          <div class="grid grid-cols-3 gap-2">
            <button
              v-for="n in [1, 2, 3, 4, 5, 6, 7, 8, 9]"
              :key="n"
              type="button"
              @click="appendDigit(n)"
              class="h-11 rounded-xl bg-[#FAF8F5] hover:bg-zinc-200 font-semibold text-base"
            >
              {{ n }}
            </button>
            <button type="button" @click="pin = ''" class="h-11 rounded-xl bg-zinc-100 text-xs font-semibold">Clear</button>
            <button type="button" @click="appendDigit(0)" class="h-11 rounded-xl bg-[#FAF8F5] hover:bg-zinc-200 font-semibold text-base">0</button>
            <button type="button" @click="pin = pin.slice(0, -1)" aria-label="Backspace" class="h-11 rounded-xl bg-zinc-100 flex items-center justify-center">
              <Delete class="w-4 h-4" />
            </button>
          </div>

          <button
            type="button"
            :disabled="pin.length !== 4"
            @click="submitPaymentPin"
            class="w-full rounded-xl bg-[#18181B] hover:bg-zinc-800 disabled:bg-zinc-300 text-white font-bold text-sm py-3.5 min-h-[48px]"
          >
            Pay {{ formatPaise(bill.grandTotalPaise) }}
          </button>
        </div>

        <!-- Step 3: Processing Animation -->
        <div v-else class="py-8 text-center space-y-4">
          <div class="w-14 h-14 mx-auto rounded-full bg-emerald-50 text-emerald-600 flex items-center justify-center">
            <Loader2 class="w-7 h-7 animate-spin" />
          </div>
          <div class="text-base font-bold">{{ stages[processingStage] }}</div>
          <div class="space-y-1.5 max-w-xs mx-auto text-left">
            <div
              v-for="(st, idx) in stages"
              :key="st"
              :class="['text-xs flex items-center gap-2', idx <= processingStage ? 'text-emerald-700 font-semibold' : 'text-zinc-400']"
            >
              <CheckCircle2 class="w-3.5 h-3.5 shrink-0" />
              <span>{{ st }}</span>
            </div>
          </div>
        </div>
      </div>
    </div>
  </div>
</template>
