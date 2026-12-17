<script setup>
import { computed, ref, watch } from 'vue'
import { X, Minus, Plus, Check } from 'lucide-vue-next'
import ProductArtwork from '@/components/common/ProductArtwork.vue'
import { formatPaise } from '@/utils/format'

const props = defineProps({
  open: { type: Boolean, default: false },
  item: { type: Object, default: null },
  editingCartItem: { type: Object, default: null },
  saving: { type: Boolean, default: false },
})

const emit = defineEmits(['close', 'save'])

const quantity = ref(1)
const selectedMods = ref(new Set())
const instructions = ref('')

watch(
  () => [props.open, props.item, props.editingCartItem],
  () => {
    if (!props.open) return
    if (props.editingCartItem) {
      quantity.value = props.editingCartItem.quantity || 1
      selectedMods.value = new Set(props.editingCartItem.modifierIds || [])
      instructions.value = props.editingCartItem.specialInstructions || ''
    } else {
      quantity.value = 1
      selectedMods.value = new Set()
      instructions.value = ''
    }
  },
  { immediate: true }
)

function toggleModifier(group, mod) {
  const next = new Set(selectedMods.value)
  if (group.selectionType === 'SINGLE') {
    for (const gm of group.modifiers || []) {
      next.delete(gm.id)
    }
    next.add(mod.id)
  } else {
    if (next.has(mod.id)) {
      next.delete(mod.id)
    } else {
      next.add(mod.id)
    }
  }
  selectedMods.value = next
}

const modifiersDeltaPaise = computed(() => {
  if (!props.item?.modifierGroups) return 0
  let sum = 0
  for (const g of props.item.modifierGroups) {
    for (const m of g.modifiers || []) {
      if (selectedMods.value.has(m.id)) {
        sum += m.priceDeltaPaise || 0
      }
    }
  }
  return sum
})

const estimatedTotalPaise = computed(() => {
  const base = props.item?.pricePaise || 0
  return (base + modifiersDeltaPaise.value) * quantity.value
})

function handleSave() {
  if (!props.item || props.saving) return
  emit('save', {
    cartItemId: props.editingCartItem?.id || 0,
    menuItemId: props.item.id,
    quantity: quantity.value,
    modifierIds: Array.from(selectedMods.value),
    specialInstructions: instructions.value.trim(),
  })
}
</script>

<template>
  <div
    v-if="open && item"
    class="fixed inset-0 z-50 flex items-end sm:items-center justify-center bg-black/50 backdrop-blur-xs"
    @click.self="$emit('close')"
  >
    <div
      role="dialog"
      aria-modal="true"
      :aria-label="`Customize ${item.name}`"
      class="w-full sm:max-w-lg bg-white rounded-t-3xl sm:rounded-3xl max-h-[90vh] flex flex-col overflow-hidden shadow-2xl"
    >
      <!-- Header -->
      <div class="p-4 sm:p-5 border-b border-zinc-100 flex items-start gap-3">
        <ProductArtwork :image-url="item.imageUrl" :name="item.name" :category-name="item.categoryName" size="sm" />
        <div class="flex-1 min-w-0">
          <div class="flex items-center gap-1.5">
            <span
              :class="[
                'w-3.5 h-3.5 rounded-xs border flex items-center justify-center shrink-0',
                item.isVeg ? 'border-emerald-600' : 'border-red-600',
              ]"
            >
              <span :class="['w-1.5 h-1.5 rounded-full', item.isVeg ? 'bg-emerald-600' : 'bg-red-600']" />
            </span>
            <h3 class="text-base font-bold truncate">{{ item.name }}</h3>
          </div>
          <p class="text-xs text-zinc-500 mt-0.5 line-clamp-2">{{ item.description }}</p>
          <div class="text-sm font-bold text-zinc-900 mt-1">{{ formatPaise(item.pricePaise) }}</div>
        </div>
        <button
          type="button"
          @click="$emit('close')"
          aria-label="Close customization sheet"
          class="p-2 rounded-full hover:bg-zinc-100 text-zinc-500 min-w-[44px] min-h-[44px] flex items-center justify-center"
        >
          <X class="w-5 h-5" />
        </button>
      </div>

      <!-- Body -->
      <div class="p-4 sm:p-5 overflow-y-auto space-y-5 flex-1">
        <div v-for="group in item.modifierGroups || []" :key="group.id" class="space-y-2.5">
          <div class="flex items-center justify-between">
            <h4 class="text-xs font-bold uppercase tracking-wider text-zinc-500">{{ group.name }}</h4>
            <span class="text-[11px] text-zinc-400">
              {{ group.selectionType === 'SINGLE' ? 'Choose one' : 'Optional' }}
            </span>
          </div>
          <div class="grid grid-cols-1 gap-2">
            <button
              v-for="mod in group.modifiers || []"
              :key="mod.id"
              type="button"
              @click="toggleModifier(group, mod)"
              :class="[
                'flex items-center justify-between px-3.5 py-3 rounded-xl border text-left transition min-h-[46px]',
                selectedMods.has(mod.id)
                  ? 'border-zinc-900 bg-amber-50/60'
                  : 'border-zinc-200 bg-white hover:bg-zinc-50',
              ]"
            >
              <div class="flex items-center gap-2.5">
                <div
                  :class="[
                    'w-5 h-5 rounded-md border flex items-center justify-center',
                    selectedMods.has(mod.id) ? 'bg-zinc-900 border-zinc-900 text-white' : 'border-zinc-300',
                  ]"
                >
                  <Check v-if="selectedMods.has(mod.id)" class="w-3.5 h-3.5" />
                </div>
                <span class="text-sm font-medium">{{ mod.name }}</span>
              </div>
              <span class="text-xs font-semibold text-zinc-600">
                {{ mod.priceDeltaPaise > 0 ? `+${formatPaise(mod.priceDeltaPaise)}` : 'Free' }}
              </span>
            </button>
          </div>
        </div>

        <!-- Special Instructions -->
        <div>
          <label for="special-notes" class="block text-xs font-bold uppercase tracking-wider text-zinc-500 mb-1.5">
            Special Instructions
          </label>
          <textarea
            id="special-notes"
            v-model="instructions"
            rows="2"
            maxlength="250"
            placeholder="E.g., serve chilled, extra straw, allergy note..."
            class="w-full rounded-xl border border-zinc-200 bg-[#FAF8F5] px-3 py-2.5 text-sm focus:outline-none focus:ring-2 focus:ring-amber-500"
          />
        </div>
      </div>

      <!-- Footer -->
      <div class="p-4 sm:p-5 border-t border-zinc-200 bg-white pb-safe flex items-center gap-3">
        <div class="inline-flex items-center rounded-xl border border-zinc-200 bg-[#FAF8F5] p-1">
          <button
            type="button"
            @click="quantity = Math.max(1, quantity - 1)"
            aria-label="Decrease quantity"
            class="w-10 h-10 rounded-lg flex items-center justify-center hover:bg-white text-zinc-700"
          >
            <Minus class="w-4 h-4" />
          </button>
          <span class="w-8 text-center text-sm font-bold">{{ quantity }}</span>
          <button
            type="button"
            @click="quantity = Math.min(50, quantity + 1)"
            aria-label="Increase quantity"
            class="w-10 h-10 rounded-lg flex items-center justify-center hover:bg-white text-zinc-700"
          >
            <Plus class="w-4 h-4" />
          </button>
        </div>

        <button
          type="button"
          :disabled="saving"
          @click="handleSave"
          class="flex-1 rounded-xl bg-[#18181B] hover:bg-zinc-800 disabled:opacity-60 text-white font-semibold text-sm py-3.5 px-4 min-h-[48px] flex items-center justify-between transition"
        >
          <span>{{ editingCartItem ? 'Update Item' : 'Add to Cart' }}</span>
          <span class="font-bold text-amber-400">{{ formatPaise(estimatedTotalPaise) }}</span>
        </button>
      </div>
    </div>
  </div>
</template>
