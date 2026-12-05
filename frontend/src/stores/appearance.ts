import { defineStore } from 'pinia'
import { computed, ref, watch } from 'vue'
import { sunWindow, type SunWindow } from '@/utils/solar'

/* ============================================================
   外观（浅色 / 深色）唯一来源
   - 四档来源：system（跟随系统） / auto（跟随日出日落） / light / dark
   - 深色 token 不再由 CSS @media 驱动，改由 <html data-scheme> 驱动：
     手选与日出日落都要能「反着系统来」，媒体查询做不到（它只认系统）
   - index.html 里有同源的内联脚本做预绘制上色，避免深色系统下白闪；
     它只读下面两个 localStorage 键，不重复任何算法
   ============================================================ */

export type AppearanceMode = 'system' | 'auto' | 'light' | 'dark'
export type ColorScheme = 'light' | 'dark'

const MODE_KEY = 'appearanceMode'
/** 预绘制快照：{ scheme, until }——内联脚本在 Vue 起来之前只知道「现在该是什么色」 */
const SNAP_KEY = 'appearanceSnap'
const COORDS_KEY = 'appearanceCoords'
/** 状态栏/chrome 色 = --surface（index.html、style.css 同一处语义，勿分叉） */
const THEME_COLOR: Record<ColorScheme, string> = { light: '#FFFFFF', dark: '#1C1C1E' }
/** 兜底重算间隔：设备休眠/改时区/跨日都会让长定时器漂移，30min 一次自愈 */
const MAX_RECHECK_MS = 30 * 60 * 1000

interface Coords {
  lat: number
  lon: number
  /** geo = 定位得到；tz = 无定位权限，按时区经度 + 中纬度估算 */
  src: 'geo' | 'tz'
}

function readMode(): AppearanceMode {
  const v = localStorage.getItem(MODE_KEY)
  return v === 'auto' || v === 'light' || v === 'dark' ? v : 'system'
}

function readCoords(): Coords | null {
  try {
    const raw = localStorage.getItem(COORDS_KEY)
    if (!raw) return null
    const c = JSON.parse(raw)
    if (typeof c?.lat === 'number' && typeof c?.lon === 'number'
      && Math.abs(c.lat) <= 90 && Math.abs(c.lon) <= 180) {
      return { lat: c.lat, lon: c.lon, src: c.src === 'geo' ? 'geo' : 'tz' }
    }
  } catch { /* 损坏的快照按无坐标处理 */ }
  return null
}

/** 无定位权限时的兜底坐标：经度由 UTC 偏移换算（15°/小时，UTC+8 → 120°E），
    纬度取中纬度 35°（日出日落时刻对纬度不敏感，±10° 约差 ±20min） */
function tzCoords(): Coords {
  const lon = Math.max(-180, Math.min(180, -new Date().getTimezoneOffset() / 4))
  return { lat: 35, lon, src: 'tz' }
}

export const useAppearanceStore = defineStore('appearance', () => {
  const mode = ref<AppearanceMode>(readMode())
  const coords = ref<Coords | null>(readCoords())
  const systemDark = ref(false)
  const autoDark = ref(false)
  const sun = ref<SunWindow | null>(null)
  const locating = ref(false)

  const scheme = computed<ColorScheme>(() => {
    if (mode.value === 'light' || mode.value === 'dark') return mode.value
    if (mode.value === 'system') return systemDark.value ? 'dark' : 'light'
    return autoDark.value ? 'dark' : 'light'
  })

  // ---------- 落盘：<html data-scheme> + theme-color + 预绘制快照 ----------
  function apply() {
    document.documentElement.setAttribute('data-scheme', scheme.value)
    const meta = document.querySelector<HTMLMetaElement>('meta[name="theme-color"]')
    if (meta) meta.setAttribute('content', THEME_COLOR[scheme.value])
    if (mode.value === 'auto' && sun.value?.next) {
      // 浅色与深色双向都写：深色系统 + 手选浅色 / 浅色系统 + 日落，两种方向都要防闪
      localStorage.setItem(SNAP_KEY, JSON.stringify({ scheme: scheme.value, until: sun.value.next.getTime() }))
    } else {
      localStorage.removeItem(SNAP_KEY)
    }
  }

  // ---------- 日出日落：重算 + 精确调度到下一次翻转 ----------
  let timer: ReturnType<typeof setTimeout> | null = null

  function schedule() {
    if (timer !== null) { clearTimeout(timer); timer = null }
    if (mode.value !== 'auto') return
    const next = sun.value?.next?.getTime()
    // +1s 越过边界取整误差；下限 5s 防抖动成环，上限 30min 兜住休眠/改系统时间
    const delay = next
      ? Math.min(Math.max(next - Date.now() + 1000, 5000), MAX_RECHECK_MS)
      : MAX_RECHECK_MS
    timer = setTimeout(recompute, delay)
  }

  function recompute() {
    if (mode.value === 'auto') {
      const c = coords.value ?? tzCoords()
      coords.value = c
      sun.value = sunWindow(new Date(), c.lat, c.lon)
      autoDark.value = sun.value.dark
    }
    apply()
    schedule()
  }

  // ---------- 定位（只在用户主动选「跟随日出日落」时请求一次） ----------
  function locate(): Promise<boolean> {
    if (!('geolocation' in navigator)) return Promise.resolve(false)
    locating.value = true
    return new Promise((resolve) => {
      navigator.geolocation.getCurrentPosition(
        (pos) => {
          const c: Coords = { lat: pos.coords.latitude, lon: pos.coords.longitude, src: 'geo' }
          coords.value = c
          localStorage.setItem(COORDS_KEY, JSON.stringify(c))
          locating.value = false
          resolve(true)
        },
        () => {
          // 拒绝/超时/非 HTTPS：保持时区估算，不打断用户
          if (!coords.value) coords.value = tzCoords()
          locating.value = false
          resolve(false)
        },
        { timeout: 8000, maximumAge: 30 * 24 * 3600 * 1000, enableHighAccuracy: false },
      )
    })
  }

  async function setMode(next: AppearanceMode) {
    mode.value = next
    localStorage.setItem(MODE_KEY, next)
    if (next === 'auto') {
      // 已有定位不再重复请求（iOS 授权后会静默返回，但仍省一次回调延迟）
      if (coords.value?.src !== 'geo') await locate()
    } else {
      sun.value = null
      if (timer !== null) { clearTimeout(timer); timer = null }
    }
    recompute()
  }

  // ---------- 系统外观监听 ----------
  const mq = window.matchMedia?.('(prefers-color-scheme: dark)')
  if (mq) {
    systemDark.value = mq.matches
    mq.addEventListener('change', (e) => { systemDark.value = e.matches })
  }

  // 定时器按 30min 上限滚动，切回前台立刻重算（休眠期间跨了日落/日出）
  document.addEventListener('visibilitychange', () => {
    if (!document.hidden && mode.value === 'auto') recompute()
  })

  watch(scheme, apply, { immediate: true })
  recompute()

  return { mode, scheme, systemDark, autoDark, coords, sun, locating, setMode, locate, recompute }
})
