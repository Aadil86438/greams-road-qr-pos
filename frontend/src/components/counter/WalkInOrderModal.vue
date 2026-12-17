<script setup>
import { computed, onMounted, ref, watch } from 'vue'
import { X, Plus, Minus, Send, Search } from 'lucide-vue-next'
import { api } from '@/api/client'
import { useNotifications } from '@/composables/useNotifications'
import { formatPaise, newIdempotencyKey } from '@/utils/format'

const props = defineProps({
  open: { type: Boolean, default: false },
  table: { type: Object, default: null },
})

const emit = defineEmits(['close', 'submitted'])
const notify = useNotifications()

const menu = ref({ categories: [], items: [] })
const search = ref('')
const draftLines = ref([])
const submitting = ref(false)

async function loadMenu() {
  try {
    menu.value = await api.getCounterMenu()
  } catch (err) {
    notify.error(err.message)
  }
}

watch(
  () => props.open,
  (isOpen) => {
    if (isOpen) {
      draftLines.value = []
      search.value = ''
      loadMenu()
    }
  }
)

onMounted(() => {
  if (props.open) loadMenu()
})

const filteredItems = computed(() => {
  const q = search.value.trim().toLowerCase()
  return (menu.value.items || []).filter((it) => {
    if (!it.isAvailable) return false
    if (!q) return true
    return it.name.toLowerCase().includes(q) || (it.categoryName || '').toLowerCase().includes(q)
  })
})

function addItem(item) {
  draftLines.value.push({
    key: Math.random().toString(36).slice(2),
    menuItemId: item.id,
    name: item.name,
    pricePaise: item.pricePaise,
    modifierGroups: item.modifierGroups || [],
    modifierIds: [],
    quantity: 1,
    specialInstructions: '',
  })
}

function toggleMod(line, modId) {
  const idx = line.modifierIds.indexOf(modId)
  if (idx >= 0) {
    line.modifierIds.splice(idx, 1)
  } else {
    line.modifierIds.push(modId)
  }
}

function lineEstPaise(line) {
  let modSum = 0
  for (const g of line.modifierGroups) {
    for (const m of g.modifiers || []) {
      if (line.modifierIds.includes(m.id)) modSum += m.priceDeltaPaise || 0
    }
  }
  return (line.pricePaise + modSum) * line.quantity
}

const totalEstPaise = computed(() => draftLines.value.reduce((s, ln) => s + lineEstPaise(ln), 0))

async function submitManual() {
  if (!props.table || !draftLines.value.length || submitting.value) return
  submitting.value = true
  try {
    const payload = {
      tableId: props.table.id,
      items: draftLines.value.map((ln) => ({
        menuItemId: ln.menuItemId,
        quantity: ln.quantity,
        modifierIds: ln.modifierIds,
        specialInstructions: ln.specialInstructions,
      })),
    }
    const res = await api.submitManualOrder(payload, newIdempotencyKey())
    notify.success(`Walk-in Order #${res.order.orderNumber} sent to kitchen`)
    emit('submitted')
    emit('close')
  } catch (err) {
    notify.error(err.message)
  } finally {
    submitting.value = false
  }
}
</script>

<template>
  <div v-if="open && table" class="fixed inset-0 z-50 flex items-center justify-center bg-black/50 p-3 sm:p-5" @click.self="$emit('close')">
    <div class="w-full max-w-4xl bg-white rounded-3xl max-h-[90vh] flex flex-col overflow-hidden shadow-2xl">
      <div class="p-4 sm:p-5 border-b border-zinc-200 flex items-center justify-between">
        <div>
          <h3 class="text-lg font-bold">Walk-in / Manual Order · Table {{ table.tableNumber }}</h3>
          <p class="text-xs text-zinc-500">Uses the live kitchen order workflow and PostgreSQL menu pricing</p>
        </div>
        <button type="button" @click="$emit('close')" aria-label="Close modal" class="p-2 rounded-full hover:bg-zinc-100">
          <X class="w-5 h-5" />
        </button>
      </div>

      <div class="flex-1 overflow-hidden grid grid-cols-1 md:grid-cols-12">
        <!-- Menu Picker -->
        <div class="md:col-span-7 border-b md:border-b-0 md:border-r border-zinc-200 p-4 overflow-y-auto space-y-3">
          <div class="relative">
            <Search class="w-4 h-4 text-zinc-400 absolute left-3 top-1/2 -translate-y-1/2" />
            <input
              v-model="search"
              type="search"
              placeholder="Search items..."
              class="w-full rounded-xl border border-zinc-200 bg-[#FAF8F5] pl-9 pr-3 py-2 text-sm"
            />
          </div>
          <div class="grid grid-cols-1 sm:grid-cols-2 gap-2">
            <button
              v-for="it in filteredItems"
              :key="it.id"
              type="button"
              @click="addItem(it)"
              class="rounded-xl border border-zinc-200 hover:border-zinc-900 bg-[#FAF8F5] p-3 text-left transition flex flex-col justify-between min-h-[72px]"
            >
              <div class="text-sm font-bold leading-snug">{{ it.name }}</div>
              <div class="flex items-center justify-between mt-2">
                <span class="text-xs font-semibold text-zinc-600">{{ formatPaise(it.pricePaise) }}</span>
                <span class="text-xs font-bold text-emerald-700 inline-flex items-center gap-0.5">
                  <Plus class="w-3.5 h-3.5" /> Add
                </span>
              </div>
            </button>
          </div>
        </div>

        <!-- Draft Order -->
        <div class="md:col-span-5 p-4 overflow-y-auto flex flex-col justify-between bg-[#FAF8F5]">
          <div class="space-y-3">
            <div class="text-xs font-bold uppercase tracking-wider text-zinc-500">
              Selected Items ({{ draftLines.length }})
            </div>
            <div v-if="!draftLines.length" class="text-sm text-zinc-500 py-8 text-center">
              Tap items on the left to add them to this walk-in order.
            </div>
            <div v-for="(ln, idx) in draftLines" :key="ln.key" class="rounded-2xl bg-white border border-zinc-200 p-3 space-y-2">
              <div class="flex items-center justify-between gap-2">
                <span class="text-sm font-bold">{{ ln.name }}</span>
                <span class="text-xs font-bold">{{ formatPaise(lineEstPaise(ln)) }}</span>
              </div>

              <div v-if="ln.modifierGroups?.length" class="flex flex-wrap gap-1.5">
                <template v-for="g in ln.modifierGroups" :key="g.id">
                  <button
                    v-for="m in g.modifiers || []"
                    :key="m.id"
                    type="button"
                    @click="toggleMod(ln, m.id)"
                    :class="[
                      'text-[11px] px-2 py-1 rounded-lg border font-medium',
                      ln.modifierIds.includes(m.id) ? 'bg-zinc-900 text-white border-zinc-900' : 'bg-zinc-50 text-zinc-700 border-zinc-200',
                    ]"
                  >
                    {{ m.name }}<span v-if="m.priceDeltaPaise > 0"> +{{ formatPaise(m.priceDeltaPaise) }}</span>
                  </button>
                </template>
              </div>

              <div class="flex items-center justify-between pt-1">
                <div class="inline-flex items-center rounded-lg border border-zinc-200">
                  <button type="button" @click="ln.quantity > 1 ? (ln.quantity -= 1) : draftLines.splice(idx, 1)" class="w-8 h-8 flex items-center justify-center">
                    <Minus class="w-3.5 h-3.5" />
                  </button>
                  <span class="w-6 text-center text-xs font-bold">{{ ln.quantity }}</span>
                  <button type="button" @click="ln.quantity += 1" class="w-8 h-8 flex items-center justify-center">
                    <Plus class="w-3.5 h-3.5" />
                  </button>
                </div>
                <input
                  v-model="ln.specialInstructions"
                  type="text"
                  placeholder="Note..."
                  class="text-xs border border-zinc-200 rounded-lg px-2 py-1 w-32"
                />
              </div>
            </div>
          </div>

          <div class="pt-4 mt-4 border-t border-zinc-200 space-y-2.5">
            <div class="flex justify-between text-sm font-bold">
              <span>Est. Subtotal (excl. GST)</span>
              <span>{{ formatPaise(totalEstPaise) }}</span>
            </div>
            <button
              type="button"
              :disabled="!draftLines.length || submitting"
              @click="submitManual"
              class="w-full rounded-xl bg-[#10B981] hover:bg-emerald-600 disabled:bg-zinc-300 text-white font-bold text-sm py-3 min-h-[46px] flex items-center justify-center gap-2"
            >
              <Send class="w-4 h-4" />
              <span>{{ submitting ? 'Submitting...' : 'Submit Walk-In Order' }}</span>
            </button>
          </div>
        </div>
      </div>
    </div>
  </div>
</template>
