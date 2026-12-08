import axios from 'axios'
import { useAuthStore } from '@/stores/auth'
import {
  backendReachable,
  noteResponse,
  noteNetworkError,
  offlineWriteError,
} from '@/utils/reachability'

export interface Baby {
  id: number
  user_id: number
  name: string
  birth_date: string
  gender: string
  avatar_color: string
  created_at: string
}

export interface FeedingRecord {
  id: number
  baby_id: number
  user_id: number
  type: string
  duration_minutes: number
  amount_ml: number
  side: string
  brand: string
  note: string
  occurred_at: string
  created_at: string
}

export interface DiaperRecord {
  id: number
  baby_id: number
  user_id: number
  type: string
  note: string
  occurred_at: string
  created_at: string
}

export interface SleepRecord {
  id: number
  baby_id: number
  user_id: number
  started_at: string
  ended_at: string | null
  note: string
  created_at: string
}

export interface TemperatureRecord {
  id: number
  baby_id: number
  user_id: number
  temperature: number
  location: string
  note: string
  occurred_at: string
  created_at: string
}

export interface OutdoorRecord {
  id: number
  baby_id: number
  user_id: number
  started_at: string
  ended_at: string | null
  note: string
  created_at: string
}

export interface SupplementRecord {
  id: number
  baby_id: number
  user_id: number
  name: string
  dosage_value: number
  dosage_unit: string
  note: string
  occurred_at: string
  created_at: string
}

export interface Record {
  id: number
  baby_id: number
  user_id: number
  record_type: string
  data: FeedingRecord | DiaperRecord | SleepRecord | TemperatureRecord | OutdoorRecord | SupplementRecord
  occurred_at: string
  created_at: string
}

export interface BabyStats {
  feeding_count: number
  diaper_count: number
  last_feeding: string
  last_diaper: string
  total_ml_today: number
  /** 今日睡眠分钟数（已按本地 0 点切分，跨夜部分计入当日） */
  sleep_duration: number
  last_sleep_end: string
  temperature_count: number
  latest_temperature: number
  last_temperature: string
  /** 今日户外分钟数（同上） */
  outdoor_duration: number
  last_outdoor_end: string
  supplement_count: number
  last_supplement: string
}

export interface DailyStats {
  date: string
  feeding_count: number
  diaper_count: number
  total_ml: number
  sleep_duration_minutes: number
  temperature_avg: number
  temperature_high: number
  outdoor_duration_minutes: number
  supplement_count: number
}

export interface CreateBabyData {
  name: string
  birth_date: string
  gender: string
  avatar_color: string
}

export interface CreateFeedingData {
  type: string
  duration_minutes: number
  amount_ml: number
  side: string
  brand: string
  note: string
  occurred_at: string
}

export interface CreateDiaperData {
  type: string
  note: string
  occurred_at: string
}

export interface UpdateRecordData {
  occurred_at?: string
  type?: string
  duration_minutes?: number
  amount_ml?: number
  side?: string
  brand?: string
  note?: string
  started_at?: string
  ended_at?: string
  temperature?: number
  location?: string
  name?: string
  dosage_value?: number
  dosage_unit?: string
}

export interface CreateSleepData {
  started_at: string
  note?: string
}

export interface CreateTemperatureData {
  temperature: number
  location?: string
  note?: string
  occurred_at: string
}

export interface CreateOutdoorData {
  started_at: string
  note?: string
}

export interface CreateSupplementData {
  name: string
  dosage_value?: number
  dosage_unit?: string
  note?: string
  occurred_at: string
}

export interface GrowthRecord {
  id: number
  baby_id: number
  user_id: number
  measured_at: string
  weight_kg: number
  height_cm: number
  head_cm: number
  note: string
  created_at: string
}

export interface GrowthStats {
  empty?: boolean
  /**
   * 测量时的月龄（整月，日内不足一天不计）。
   * 为 -1 表示宝宝未填出生日期、月龄未知，此时 *_grade 均为空串。
   */
  age_months?: number
  gender?: string
  /** 档案实际选择：male / female / ''（保密） */
  gender_label?: string
  /** 档案为「保密」时百分位暂按女宝标准计算 */
  gender_fallback?: boolean
  weight_kg?: number
  height_cm?: number
  head_cm?: number
  weight_pct?: number
  height_pct?: number
  head_pct?: number
  /**
   * 五级评价，WS/T 423-2022 表1「儿童生长水平的百分位数评价方法」：
   * 上（≥P97）/ 中上（P75–P97）/ 中（P25–P75）/ 中下（P3–P25）/ 下（<P3）。
   * 正常范围 P3–P97。空串表示无档位：该项未测量、月龄未知（未填出生日期），
   * 或月龄超出该指标表覆盖范围（头围标准仅至 36 月、体重身高至 81 月）。
   * 界面判定以本字段为准，*_pct 仅为插值近似，仅供参考。
   */
  weight_grade?: string
  height_grade?: string
  head_grade?: string
}

export interface GrowthReferencePoint {
  month: number
  p3: number
  p25: number
  p50: number
  p75: number
  p97: number
}

export interface GrowthReferenceMetric {
  unit: string
  max_months: number
  points: GrowthReferencePoint[]
}

export interface GrowthReference {
  gender: string
  weight: GrowthReferenceMetric
  height: GrowthReferenceMetric
  head: GrowthReferenceMetric
}

export interface CreateGrowthData {
  measured_at: string
  weight_kg: number
  height_cm: number
  head_cm: number
  note?: string
}

const api = axios.create({
  baseURL: '/api',
  timeout: 10000,
  headers: { 'Content-Type': 'application/json' },
})

// 会改数据的动作。离线时这些请求注定无效（拿不到响应），故在发出前拦掉，
// 避免用户以为存上了、并避免请求/响应丢失造成的「实际已写入但前端报失败」。
// 只拦变更类，读取放行——离线时读至少能拿到明确错误而不是静默卡住。
const MUTATIONS = new Set(['post', 'put', 'patch', 'delete'])

api.interceptors.request.use((config) => {
  const auth = useAuthStore()
  if (auth.token) {
    config.headers.Authorization = `Bearer ${auth.token}`
  }
  config.headers['X-Timezone-Offset'] = String(-new Date().getTimezoneOffset())
  if (!backendReachable.value && MUTATIONS.has((config.method || 'get').toLowerCase())) {
    return Promise.reject(offlineWriteError())
  }
  return config
})

api.interceptors.response.use(
  (res) => {
    noteResponse()
    return res
  },
  (err) => {
    // 有 response（含 4xx/5xx）说明后端在线；只有「连响应都没有」才可能是真离线
    if (err.response) noteResponse()
    else noteNetworkError()
    if (err.response?.status === 401) {
      const auth = useAuthStore()
      auth.logout()
      window.location.href = '/login'
    }
    return Promise.reject(err)
  }
)

/**
 * 统一的写入失败提示：区分「请求根本没发出去/没收到响应」（断网、后端进程已停）
 * 与「服务端返回了业务错误」。断网时 axios 没有 response 对象，此时笼统的
 * 「保存失败」会让用户以为数据已存或可重试，实际记录已经丢失，故明确告知未保存。
 */
export function writeErrorMessage(e: any, fallback = '保存失败'): string {
  // 被请求拦截器拦下的「已知离线写入」——不是失败，是根本没发出去
  if (e?.offline) return '当前离线，无法保存新记录'
  if (!e?.response) return '当前离线或后端不可用，本次操作未生效'
  return e.response?.data?.error || fallback
}

export const authAPI = {
  register: (username: string, password: string) =>
    api.post('/auth/register', { username, password }),
  login: (username: string, password: string) =>
    api.post('/auth/login', { username, password }),
  getMe: () => api.get('/me'),
}

export const babyAPI = {
  list: () => api.get<Baby[]>('/babies'),
  get: (id: number) => api.get<Baby>(`/babies/${id}`),
  create: (data: CreateBabyData) => api.post<Baby>('/babies', data),
  update: (id: number, data: Partial<CreateBabyData>) => api.put<Baby>(`/babies/${id}`, data),
  delete: (id: number) => api.delete(`/babies/${id}`),
  stats: (id: number) => api.get<BabyStats>(`/babies/${id}/stats`),
  trend: (id: number, days?: number) => {
    const params = days ? { days } : {}
    return api.get<DailyStats[]>(`/babies/${id}/trend`, { params })
  },
  latestFeeding: (id: number) => api.get<FeedingRecord>(`/babies/${id}/latest-feeding`),
  latestTemperature: (id: number) => api.get<{ temperature: number; location: string; note: string }>(`/babies/${id}/latest-temperature`),
  latestSupplement: (id: number) => api.get<{ name: string; dosage_value: number; dosage_unit: string; note: string }>(`/babies/${id}/latest-supplement`),
  growth: (id: number) => api.get<GrowthRecord[]>(`/babies/${id}/growth`),
  growthStats: (id: number) => api.get<GrowthStats>(`/babies/${id}/growth/stats`),
  growthReference: (id: number) => api.get<GrowthReference>(`/babies/${id}/growth/reference`),
  createGrowth: (id: number, data: CreateGrowthData) => api.post<{ id: number }>(`/babies/${id}/growth`, data),
  updateGrowth: (id: number, data: CreateGrowthData) => api.put<{ id: number }>(`/growth/${id}`, data),
  deleteGrowth: (id: number) => api.delete(`/growth/${id}`),
}

export const recordAPI = {
  // 单条读取（编辑页加载用）——列表窗口反查拿不到窗口外的记录，点编辑会毫无反应
  get: (id: number, type: string) =>
    api.get<Record>(`/records/${id}`, { params: { type } }),
  list: (babyId: number, opts: { type?: string; days?: number; offset?: number; limit?: number } = {}) => {
    const params: Record<string, string | number> = {}
    if (opts.type) params.type = opts.type
    if (opts.days) params.days = opts.days
    if (opts.offset !== undefined) params.offset = opts.offset
    if (opts.limit) params.limit = opts.limit
    return api.get<Record[]>(`/babies/${babyId}/records`, { params })
  },
  count: (babyId: number, type?: string) => {
    const params: Record<string, string> = {}
    if (type) params.type = type
    return api.get<{ feeding_count: number; diaper_count: number; sleep_count: number; temperature_count: number; outdoor_count: number; supplement_count: number; total: number }>(`/babies/${babyId}/records/count`, { params })
  },
  createFeeding: (babyId: number, data: CreateFeedingData) =>
    api.post<Record>(`/babies/${babyId}/feeding`, data),
  createDiaper: (babyId: number, data: CreateDiaperData) =>
    api.post<Record>(`/babies/${babyId}/diaper`, data),
  createSleepStart: (babyId: number, data: CreateSleepData) =>
    api.post<Record>(`/babies/${babyId}/sleep/start`, data),
  stopSleep: (babyId: number, sleepId: number, data: { ended_at: string; note?: string }) =>
    api.put<Record>(`/babies/${babyId}/sleep/${sleepId}/stop`, data),
  getCurrentSleep: (babyId: number) =>
    api.get<SleepRecord | Record<string, never>>(`/babies/${babyId}/sleep/current`),
  createTemperature: (babyId: number, data: CreateTemperatureData) =>
    api.post<Record>(`/babies/${babyId}/temperature`, data),
  createSupplement: (babyId: number, data: CreateSupplementData) =>
    api.post<Record>(`/babies/${babyId}/supplement`, data),
  createOutdoorStart: (babyId: number, data: CreateOutdoorData) =>
    api.post<Record>(`/babies/${babyId}/outdoor/start`, data),
  stopOutdoor: (babyId: number, outdoorId: number, data: { ended_at: string; note?: string }) =>
    api.put<Record>(`/babies/${babyId}/outdoor/${outdoorId}/stop`, data),
  getCurrentOutdoor: (babyId: number) =>
    api.get<OutdoorRecord | Record<string, never>>(`/babies/${babyId}/outdoor/current`),
  exportRecords: async (babyId: number, days?: number, format?: 'csv' | 'pdf') => {
    const params: Record<string, string | number> = {}
    if (days) params.days = days
    if (format) params.format = format
    return api.get(`/babies/${babyId}/export`, { params, responseType: 'blob' })
  },
  update: (id: number, type: string, data: UpdateRecordData) =>
    api.put<Record>(`/records/${id}?type=${type}`, data),
  delete: (id: number, type: string) =>
    api.delete(`/records/${id}?type=${type}`),
}

export const familyAPI = {
  getMyFamily: () => api.get('/family'),
  join: (inviteCode: string) => api.post('/family/join', { invite_code: inviteCode }),
  leave: () => api.post('/family/leave'),
  regenerateCode: () => api.post('/family/regenerate-code'),
}

export const backupAPI = {
  // 整库 SQLite 快照：可直接替换 app.db 使用，与 CSV/PDF「导出记录」是两回事
  download: () => api.get('/backup', { responseType: 'blob' }),
}

export default api
