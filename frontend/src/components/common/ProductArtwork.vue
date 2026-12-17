<script setup>
import { computed } from 'vue'
import { Citrus, CupSoda, IceCreamCone, Salad, Sandwich, Sparkles } from 'lucide-vue-next'

const props = defineProps({
  imageUrl: { type: String, default: '' },
  name: { type: String, default: '' },
  categoryName: { type: String, default: '' },
  size: { type: String, default: 'md' }, // sm | md | lg
})

const theme = computed(() => {
  const cat = (props.categoryName || '').toLowerCase()
  const nm = (props.name || '').toLowerCase()

  if (nm.includes('mango')) {
    return { bg: 'bg-amber-100', text: 'text-amber-700', icon: Sparkles }
  }
  if (nm.includes('watermelon') || nm.includes('pomegranate')) {
    return { bg: 'bg-rose-100', text: 'text-rose-700', icon: CupSoda }
  }
  if (nm.includes('chocolate') || nm.includes('oreo')) {
    return { bg: 'bg-stone-200', text: 'text-stone-800', icon: CupSoda }
  }
  if (nm.includes('avocado') || nm.includes('coconut') || nm.includes('mint')) {
    return { bg: 'bg-emerald-100', text: 'text-emerald-700', icon: Citrus }
  }
  if (cat.includes('signature')) {
    return { bg: 'bg-amber-100', text: 'text-amber-800', icon: Sparkles }
  }
  if (cat.includes('juice')) {
    return { bg: 'bg-orange-100', text: 'text-orange-700', icon: Citrus }
  }
  if (cat.includes('shake') || cat.includes('smoothie')) {
    return { bg: 'bg-yellow-100', text: 'text-yellow-800', icon: CupSoda }
  }
  if (cat.includes('dessert') || cat.includes('bowl')) {
    return { bg: 'bg-emerald-100', text: 'text-emerald-800', icon: props.name.toLowerCase().includes('bowl') ? Salad : IceCreamCone }
  }
  return { bg: 'bg-amber-50', text: 'text-amber-900', icon: Sandwich }
})

const sizeClasses = computed(() => {
  if (props.size === 'sm') return 'w-14 h-14 rounded-xl'
  if (props.size === 'lg') return 'w-20 h-20 rounded-2xl'
  return 'w-20 h-20 sm:w-24 sm:h-24 rounded-2xl'
})
</script>

<template>
  <div :class="[sizeClasses, theme.bg, 'shrink-0 overflow-hidden flex items-center justify-center border border-black/5']">
    <img
      v-if="imageUrl"
      :src="imageUrl"
      :alt="name"
      class="w-full h-full object-cover"
    />
    <component v-else :is="theme.icon" :class="['w-7 h-7', theme.text]" />
  </div>
</template>
