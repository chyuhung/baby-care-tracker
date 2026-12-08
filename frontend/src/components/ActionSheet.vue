<template>
  <Teleport to="body">
    <transition name="sheet-mask">
      <div v-if="open" class="fixed inset-0 z-[80] flex items-end justify-center bg-black/35" @click.self="cancel">
        <transition name="sheet-panel" appear>
          <!-- tabindex="-1"：打开时把焦点放在面板容器而非按钮上。放在「取消」上会让 WebKit 把这次
               脚本聚焦判成键盘意图而画出 :focus-visible 环（暗色下 --primary 粉红，看起来像红框），
               且只在页面本会话尚无指针交互时出现 —— 即「首次打开有、点过一次后不再有」。
               容器不在 Tab 序列里，键盘用户按一次 Tab 才进入选项，那时是真实键盘操作，环正常显示。 -->
          <div v-if="open" ref="panelRef" tabindex="-1" class="w-full max-w-[480px] px-3 pb-safe space-y-2"
            role="menu" aria-modal="true" :aria-label="title">
            <!-- 上组：选项列表 -->
            <div class="bg-surface rounded-2xl overflow-hidden shadow-sheet">
              <div class="pt-2.5 flex justify-center">
                <span class="w-9 h-1 rounded-full bg-border-color"></span>
              </div>
              <div v-if="title || description" class="px-4 pt-2.5 pb-1">
                <p v-if="title" class="text-center text-[15px] font-semibold text-text-primary">{{ title }}</p>
                <p v-if="description" class="text-center text-[13px] text-text-secondary mt-1 leading-relaxed">{{ description }}</p>
              </div>
              <div class="divide-y divide-border-color/60">
                <button v-for="opt in options" :key="opt.value" type="button" role="menuitem"
                  class="w-full px-4 py-3.5 flex items-center gap-3 min-h-[44px] text-left btn-press disabled:opacity-60"
                  :disabled="loading !== ''" @click="onSelect(opt.value)">
                  <span class="w-9 h-9 rounded-xl flex items-center justify-center shrink-0 bg-primary/10">
                    <svg class="w-5 h-5 text-primary-deep" fill="none" stroke="currentColor" viewBox="0 0 24 24"
                      stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round">
                      <path :d="opt.icon" />
                    </svg>
                  </span>
                  <span class="flex-1 min-w-0">
                    <span class="block text-[17px] font-medium text-text-primary">{{ opt.label }}</span>
                    <span v-if="opt.sub" class="block text-[13px] text-text-secondary mt-0.5">{{ opt.sub }}</span>
                  </span>
                  <ActivityIndicator v-if="loading === opt.value" :size="18" class="text-text-secondary" />
                  <!-- 单选语义（如「外观」四档）：当前值打勾，与 iOS 操作表一致 -->
                  <svg v-else-if="selected === opt.value" class="w-5 h-5 shrink-0 text-primary-deep" fill="none"
                    stroke="currentColor" viewBox="0 0 24 24" aria-label="已选中">
                    <path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M5 13l4 4L19 7" />
                  </svg>
                </button>
              </div>
            </div>
            <!-- 取消（独立成组） -->
            <button type="button" role="menuitem" @click="cancel"
              class="w-full py-4 bg-surface rounded-2xl text-[17px] font-semibold text-text-primary shadow-sheet btn-press">
              {{ cancelText }}
            </button>
          </div>
        </transition>
      </div>
    </transition>
  </Teleport>
</template>

<script setup lang="ts">
import { ref, watch, nextTick, onUnmounted } from 'vue'
import ActivityIndicator from './ActivityIndicator.vue'

export interface ActionSheetOption {
  value: string
  label: string
  sub?: string
  icon: string
}

const props = withDefaults(defineProps<{
  open: boolean
  title?: string
  description?: string
  options: ActionSheetOption[]
  cancelText?: string
  /** 正在处理中的选项 value（非空时禁用全部选项并在此行显示 spinner） */
  loading?: string
  /** 当前值 value：命中项右侧打勾（单选列表用；不传则纯动作表） */
  selected?: string
}>(), {
  title: '',
  description: '',
  cancelText: '取消',
  loading: '',
  selected: '',
})

const emit = defineEmits<{
  (e: 'select', value: string): void
  (e: 'cancel'): void
  (e: 'update:open', v: boolean): void
}>()

const panelRef = ref<HTMLElement | null>(null)
let prevOverflow = ''

function onKeydown(e: KeyboardEvent) {
  if (e.key === 'Escape') { e.preventDefault(); cancel(); return }
  if (e.key !== 'Tab' || !panelRef.value) return
  const focusables = Array.from(
    panelRef.value.querySelectorAll<HTMLElement>('button:not([disabled])'),
  )
  if (!focusables.length) return
  const first = focusables[0]
  const last = focusables[focusables.length - 1]
  const active = document.activeElement as HTMLElement | null
  // active === panelRef：刚打开时焦点在容器上（见 watch），shift+Tab 要回到最后一个按钮，
  // 否则默认行为会把焦点移出弹层
  if (e.shiftKey && (active === first || active === panelRef.value || !panelRef.value.contains(active))) {
    e.preventDefault(); last.focus()
  } else if (!e.shiftKey && active === last) {
    e.preventDefault(); first.focus()
  }
}

watch(() => props.open, async (v) => {
  if (v) {
    prevOverflow = document.body.style.overflow
    document.body.style.overflow = 'hidden'
    window.addEventListener('keydown', onKeydown)
    await nextTick()
    // preventScroll：iOS 上聚焦可能把页面滚动到元素位置，弹层贴底时会顶动视口
    panelRef.value?.focus({ preventScroll: true })
  } else {
    document.body.style.overflow = prevOverflow
    window.removeEventListener('keydown', onKeydown)
  }
})

onUnmounted(() => {
  document.body.style.overflow = prevOverflow
  window.removeEventListener('keydown', onKeydown)
})

function onSelect(value: string) {
  emit('select', value)
}

function cancel() {
  emit('cancel')
  emit('update:open', false)
}
</script>