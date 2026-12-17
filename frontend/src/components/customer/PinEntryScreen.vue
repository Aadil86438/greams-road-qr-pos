<script setup>
import { ref } from 'vue'
import { Lock, ShieldAlert, Smartphone, HelpCircle, ArrowLeft, Delete } from 'lucide-vue-next'

const props = defineProps({
  resolveInfo: { type: Object, required: true },
  loading: { type: Boolean, default: false },
  errorMessage: { type: String, default: '' },
})

const emit = defineEmits(['start-session', 'recover-session'])

const mode = ref(props.resolveInfo?.needsRecovery ? 'locked-notice' : 'pin')
const pin = ref('')
const showWrongTable = ref(false)

function appendDigit(d) {
  if (pin.value.length < 4) {
    pin.value += String(d)
  }
}

function backspace() {
  pin.value = pin.value.slice(0, -1)
}

function submitPin() {
  if (pin.value.length !== 4 || props.loading) return
  if (props.resolveInfo?.needsRecovery) {
    emit('recover-session', pin.value)
  } else {
    emit('start-session', pin.value)
  }
}
</script>

<template>
  <div class="min-h-screen bg-[#FAF8F5] text-[#18181B] flex flex-col justify-between px-4 py-6 max-w-md mx-auto">
    <div>
      <!-- Brand + Table Confirmation -->
      <div class="flex items-center justify-between gap-2 mb-5">
        <RouterLink to="/" class="inline-flex items-center gap-1 text-xs font-medium text-zinc-500 hover:text-zinc-900 min-h-[36px]">
          <ArrowLeft class="w-4 h-4" />
          Launcher
        </RouterLink>
        <button
          type="button"
          @click="showWrongTable = !showWrongTable"
          class="inline-flex items-center gap-1 text-xs font-medium text-zinc-500 hover:text-zinc-900 underline underline-offset-2 min-h-[36px]"
        >
          <HelpCircle class="w-3.5 h-3.5" />
          Wrong table?
        </button>
      </div>

      <div v-if="showWrongTable" class="mb-4 rounded-2xl border border-amber-300 bg-amber-50 p-3.5 text-xs text-amber-950">
        Please check the table tent number on your table. If this isn't <strong>Table {{ resolveInfo.table.tableNumber }}</strong>, scan the QR code on your own table or ask our staff.
      </div>

      <div class="rounded-3xl bg-[#18181B] text-white p-5 shadow-sm">
        <div class="text-xs uppercase tracking-widest text-amber-400 font-semibold">
          {{ resolveInfo.organisation.name }}
        </div>
        <div class="text-xl sm:text-2xl font-bold mt-1">
          You're ordering for TABLE {{ resolveInfo.table.tableNumber }}
        </div>
        <div class="text-xs text-zinc-300 mt-1">
          {{ resolveInfo.table.label }} · {{ resolveInfo.branch.name }}
        </div>
      </div>

      <!-- Active Session on Another Device Notice -->
      <div v-if="resolveInfo.needsRecovery && mode === 'locked-notice'" class="mt-5 rounded-3xl bg-white border border-zinc-200 p-6 shadow-sm">
        <div class="w-12 h-12 rounded-2xl bg-amber-100 text-amber-800 flex items-center justify-center mb-4">
          <Smartphone class="w-6 h-6" />
        </div>
        <h2 class="text-lg font-bold leading-snug">
          Table {{ resolveInfo.table.tableNumber }} already has an active ordering session.
        </h2>
        <p class="text-sm text-zinc-600 mt-2 leading-relaxed">
          Please continue ordering from the device currently in use. Need help? Ask our staff.
        </p>
        <p class="text-xs text-zinc-500 mt-3 leading-relaxed">
          Only one active phone can control a table's cart at a time. If your phone battery died or you need to switch devices, you can recover this session using the Table PIN.
        </p>

        <button
          type="button"
          @click="mode = 'pin'; pin = ''"
          class="mt-5 w-full rounded-xl bg-[#18181B] hover:bg-zinc-800 text-white font-semibold text-sm px-4 py-3.5 min-h-[48px] transition"
        >
          Recover this table session
        </button>
      </div>

      <!-- PIN Entry Screen -->
      <div v-else class="mt-5 rounded-3xl bg-white border border-zinc-200 p-5 sm:p-6 shadow-sm">
        <div class="flex items-center gap-2.5 mb-2">
          <div class="w-9 h-9 rounded-xl bg-amber-100 text-amber-800 flex items-center justify-center">
            <Lock class="w-4 h-4" />
          </div>
          <div>
            <h2 class="text-base font-bold">
              {{ resolveInfo.needsRecovery ? 'Enter Table PIN to Recover Session' : 'Enter 4-digit Table PIN' }}
            </h2>
            <p class="text-xs text-zinc-500">
              {{ resolveInfo.needsRecovery ? 'Control will move to this phone and revoke the previous device.' : 'Found on the wooden stand at your table' }}
            </p>
          </div>
        </div>

        <div
          v-if="resolveInfo.demoHintPin"
          class="mt-3 rounded-xl bg-emerald-50 border border-emerald-200 px-3 py-2 text-xs text-emerald-900 flex items-center justify-between"
        >
          <span>Demo Table PIN:</span>
          <button
            type="button"
            @click="pin = resolveInfo.demoHintPin"
            class="font-mono font-bold text-sm underline underline-offset-2 text-emerald-800"
          >
            {{ resolveInfo.demoHintPin }} (Tap to fill)
          </button>
        </div>

        <!-- PIN Dots Display -->
        <div class="mt-5 flex justify-center gap-3" aria-label="4 digit PIN display">
          <div
            v-for="idx in 4"
            :key="idx"
            :class="[
              'w-12 h-14 rounded-2xl border-2 flex items-center justify-center text-2xl font-bold transition',
              pin.length >= idx ? 'border-zinc-900 bg-zinc-900 text-white' : 'border-zinc-200 bg-[#FAF8F5] text-zinc-400',
            ]"
          >
            {{ pin.length >= idx ? '•' : '' }}
          </div>
        </div>

        <!-- Also accessible numeric input for keyboard users -->
        <div class="mt-3 text-center">
          <input
            v-model="pin"
            type="password"
            inputmode="numeric"
            maxlength="4"
            autocomplete="one-time-code"
            aria-label="4-digit Table PIN"
            placeholder="Or type 4-digit PIN"
            class="w-44 text-center text-xs rounded-lg border border-zinc-200 px-2.5 py-1.5 focus:outline-none focus:ring-2 focus:ring-amber-500"
            @keyup.enter="submitPin"
          />
        </div>

        <div v-if="errorMessage" class="mt-4 rounded-xl bg-red-50 border border-red-200 p-3 text-xs text-red-800 flex items-start gap-2">
          <ShieldAlert class="w-4 h-4 shrink-0 mt-0.5 text-red-600" />
          <span>{{ errorMessage }}</span>
        </div>

        <!-- Mobile Touch Keypad -->
        <div class="mt-4 grid grid-cols-3 gap-2.5">
          <button
            v-for="n in [1, 2, 3, 4, 5, 6, 7, 8, 9]"
            :key="n"
            type="button"
            @click="appendDigit(n)"
            class="h-12 rounded-xl bg-[#FAF8F5] hover:bg-zinc-200/70 active:bg-zinc-200 font-semibold text-lg transition"
          >
            {{ n }}
          </button>
          <button
            type="button"
            @click="pin = ''"
            class="h-12 rounded-xl bg-zinc-100 hover:bg-zinc-200 text-xs font-semibold text-zinc-600"
          >
            Clear
          </button>
          <button
            type="button"
            @click="appendDigit(0)"
            class="h-12 rounded-xl bg-[#FAF8F5] hover:bg-zinc-200/70 active:bg-zinc-200 font-semibold text-lg transition"
          >
            0
          </button>
          <button
            type="button"
            @click="backspace"
            aria-label="Backspace"
            class="h-12 rounded-xl bg-zinc-100 hover:bg-zinc-200 flex items-center justify-center text-zinc-700"
          >
            <Delete class="w-5 h-5" />
          </button>
        </div>

        <button
          type="button"
          :disabled="pin.length !== 4 || loading"
          @click="submitPin"
          class="mt-4 w-full rounded-xl bg-[#10B981] hover:bg-emerald-600 disabled:bg-zinc-300 disabled:text-zinc-500 text-white font-bold text-sm py-3.5 min-h-[48px] transition shadow-sm"
        >
          {{ loading ? 'Verifying PIN...' : resolveInfo.needsRecovery ? 'Recover Table Session' : 'Start Ordering' }}
        </button>
      </div>
    </div>

    <div class="mt-6 text-center text-[11px] text-zinc-500">
      Fruit Shop on Greams Road · Contactless Table Ordering
    </div>
  </div>
</template>
