/* ============================================================
   日出日落计算（NOAA 太阳位置公式，与 SunCalc 同源）
   - 纯函数、零依赖；误差 ≈ ±1 分钟，远超「几点切深色」的需求
   - 全部用自纪元毫秒（Date）进出，调用方不需要关心时区：
     传入的「日期」按设备本地日历日取值（内部取当日 12:00 定位太阳过中天的那一天）
   - 极昼/极夜（|lat| 高纬夏日/冬日）无日出日落，返回 null + polarDay 标记
   ============================================================ */

const RAD = Math.PI / 180
const DAY_MS = 86400000
const J1970 = 2440588
const J2000 = 2451545
/** 地轴倾角 */
const OBLIQUITY = RAD * 23.4397
/** 日出日落标准高度角：含大气折射 0.567° 与日面半径 0.266° */
const HORIZON = RAD * -0.833

const toJulian = (ms: number) => ms / DAY_MS - 0.5 + J1970
const fromJulian = (j: number) => new Date((j + 0.5 - J1970) * DAY_MS)
const toDays = (ms: number) => toJulian(ms) - J2000

export interface DaySunTimes {
  /** 当日日出时刻；极昼/极夜为 null */
  sunrise: Date | null
  sunset: Date | null
  /** 无日出日落时：true = 极昼（全天亮），false = 极夜（全天黑）；正常日为 null */
  polarDay: boolean | null
}

/** 取 date 所在本地日历日的正午——太阳过中天所在的那一天，避开跨日/时区偏移 */
function localNoon(date: Date): Date {
  return new Date(date.getFullYear(), date.getMonth(), date.getDate(), 12)
}

/** 某地某个本地日历日的日出日落 */
export function daySunTimes(date: Date, lat: number, lon: number): DaySunTimes {
  const lw = RAD * -lon
  const phi = RAD * lat
  const d = toDays(localNoon(date).getTime())
  // 最近的太阳过中天日（n 为整数天序号，lw/2π 把经度折算成天的偏移）
  const n = Math.round(d - 0.0009 - lw / (2 * Math.PI))
  const ds = 0.0009 + lw / (2 * Math.PI) + n
  const M = RAD * (357.5291 + 0.98560028 * ds) // 太阳平近点角
  const C = RAD * (1.9148 * Math.sin(M) + 0.02 * Math.sin(2 * M) + 0.0003 * Math.sin(3 * M)) // 中心差
  const L = M + C + RAD * 102.9372 + Math.PI // 黄经
  const dec = Math.asin(Math.sin(OBLIQUITY) * Math.sin(L)) // 赤纬
  const jNoon = J2000 + ds + 0.0053 * Math.sin(M) - 0.0069 * Math.sin(2 * L) // 过中天（真太阳时）

  const cosH = (Math.sin(HORIZON) - Math.sin(phi) * Math.sin(dec)) / (Math.cos(phi) * Math.cos(dec))
  if (!(cosH >= -1 && cosH <= 1)) {
    // 无解：正午太阳高度 > 地平线即极昼，否则极夜
    const noonAlt = 90 - Math.abs(lat - dec / RAD)
    return { sunrise: null, sunset: null, polarDay: noonAlt > 0 }
  }
  const halfArc = Math.acos(cosH) / (2 * Math.PI) // 半日弧（单位：天）
  return {
    sunrise: fromJulian(jNoon - halfArc),
    sunset: fromJulian(jNoon + halfArc),
    polarDay: null,
  }
}

export interface SunWindow {
  sunrise: Date | null
  sunset: Date | null
  polarDay: boolean | null
  /** 下一次与「日升/日落」对齐的切换时刻；极昼极夜为 null */
  next: Date | null
  /** 现在是否应处于深色（日落后 → 次日日出前） */
  dark: boolean
}

/**
 * 当前时刻的「昼夜窗口」：给出是否深色 + 下一次该翻转的时刻。
 * 语义刻意选「日落后即深色、日出即浅色」——婴儿夜里喂奶看屏幕，这段正是需要护眼的时段。
 */
export function sunWindow(now: Date, lat: number, lon: number): SunWindow {
  const today = daySunTimes(now, lat, lon)
  const t = now.getTime()
  const { sunrise, sunset } = today

  if (!sunrise || !sunset) {
    const polarDay = today.polarDay === true
    return { sunrise, sunset, polarDay, next: null, dark: !polarDay }
  }
  if (t < sunrise.getTime()) {
    // 凌晨：仍属昨夜之暗，下一次翻转 = 今天日出
    return { sunrise, sunset, polarDay: null, next: sunrise, dark: true }
  }
  if (t < sunset.getTime()) {
    return { sunrise, sunset, polarDay: null, next: sunset, dark: false }
  }
  // 日落后：下一次翻转 = 明天的日出
  const tomorrow = new Date(now.getFullYear(), now.getMonth(), now.getDate() + 1, 12)
  const nextSun = daySunTimes(tomorrow, lat, lon)
  return { sunrise, sunset, polarDay: null, next: nextSun.sunrise, dark: true }
}
