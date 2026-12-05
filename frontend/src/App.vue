<template>
  <div class="min-h-dvh bg-bg-main flex flex-col">
    <Toast />
    <!-- 刻意不加 <transition>：深页 push/pop 与登录切换同样瞬时替换。
         name="page" mode="out-in" + opacity 0.2s 的交接空档（旧页淡出结束 → 新页插入之间必然空一帧）
         会被浅灰页面底色放大成可见闪动；去掉后切页零延迟。下方注释记了将来若要上
         iOS 标准横向滑动的约束：transform 层在 iOS 上会吞掉新页首点，须真机验证再用。 -->
    <router-view v-slot="{ Component }">
      <!-- 缓存 MainLayout：进入深页（成长/记录表单等）不销毁标签页，返回时滚动与状态原样恢复。
           登录态驱动 include：登出即清空缓存，避免重登录闪旧账号数据 -->
      <keep-alive :include="cacheInclude">
        <component :is="Component" />
      </keep-alive>
    </router-view>
  </div>
</template>

<script setup lang="ts">
import { computed, watch } from 'vue'
import Toast from '@/components/Toast.vue'
import { useAuthStore } from '@/stores/auth'
import { useAppStore } from '@/stores/app'
import { useAppearanceStore } from '@/stores/appearance'
import { onMounted } from 'vue'

const auth = useAuthStore()
const app = useAppStore()
// 外观实例化即完成初始化：写 <html data-scheme> + theme-color，并按系统偏好/日出日落
// 排好下一次翻转的定时器（深色 token 由 data-scheme 驱动，见 style.css 顶部说明）
useAppearanceStore()

const cacheInclude = computed(() => (auth.isLoggedIn ? 'MainLayout' : ''))

// data-theme 落在 <html> 上而不是 #app 内的 div：CSS 自定义属性在「声明处」解析后继承——
// style.css 的 :root 块里凡用 var() 引用其他主题 token 的声明，不会为后代元素上的
// data-theme 重算，深浅/男女主题切换会残留旧值。裸属性选择器 [data-theme=x] 对 html 同样生效。
watch(() => app.theme, (t) => document.documentElement.setAttribute('data-theme', t), { immediate: true })

// 状态栏/chrome 颜色由 index.html 的 theme-color meta 承载，运行时由 stores/appearance.ts
// 按实际外观（含日出日落）改写：浅色 #FFFFFF / 深色 #1C1C1E = --surface（= NavBar 顶栏色）。
// `html` 画布同色（style.css），故安装态与浏览器顶部三处（状态栏/chrome、画布、标题栏）恒为一体。
onMounted(() => {
  auth.restoreSession()
})
</script>
