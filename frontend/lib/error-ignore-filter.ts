import { useEffect, useMemo, useState } from "react"

export type IgnoredErrorClassKey =
  | "client_4xx"
  | "model_404"
  | "recovered_200"
  | "rate_limit_429"

export interface ErrorIgnoreOption {
  key: IgnoredErrorClassKey
  label: string
  hint: string
}

export const ERROR_IGNORE_OPTIONS: ErrorIgnoreOption[] = [
  {
    key: "client_4xx",
    label: "客户端 4xx",
    hint: "忽略客户端请求参数错误 400 / 422 / 499（对齐 Sub2API）",
  },
  {
    key: "model_404",
    label: "模型 404",
    hint: "忽略未开放或拼错模型名的 model_not_found / 404",
  },
  {
    key: "recovered_200",
    label: "已重试 200",
    hint: "忽略网关切号重试后最终成功的上游记录（status_code=200）",
  },
  {
    key: "rate_limit_429",
    label: "上游 429/529",
    hint: "忽略上游并发/频率限流，仅聚焦 5xx 与网络硬断连",
  },
]

export const DEFAULT_IGNORED_ERROR_CLASSES: IgnoredErrorClassKey[] = [
  "client_4xx",
  "model_404",
]

const STORAGE_KEY = "ohlao_ops_ignored_error_classes_v1"
const SYNC_EVENT = "ohlao-ops-ignored-errors-changed"
const ALLOWED_SET = new Set<IgnoredErrorClassKey>(ERROR_IGNORE_OPTIONS.map((o) => o.key))
const ORDER_MAP = new Map<IgnoredErrorClassKey, number>(
  ERROR_IGNORE_OPTIONS.map((o, idx) => [o.key, idx]),
)

export function normalizeIgnoredErrorClasses(values: string[]): IgnoredErrorClassKey[] {
  const unique = new Set<IgnoredErrorClassKey>()
  for (const val of values) {
    if (ALLOWED_SET.has(val as IgnoredErrorClassKey)) {
      unique.add(val as IgnoredErrorClassKey)
    }
  }
  return Array.from(unique).sort(
    (a, b) => (ORDER_MAP.get(a) ?? 99) - (ORDER_MAP.get(b) ?? 99),
  )
}

export function serializeIgnoredErrorClasses(values: IgnoredErrorClassKey[]): string {
  const normalized = normalizeIgnoredErrorClasses(values)
  return normalized.length > 0 ? normalized.join(",") : "none"
}

function readStoredIgnoredClasses(): IgnoredErrorClassKey[] {
  if (typeof window === "undefined") {
    return DEFAULT_IGNORED_ERROR_CLASSES
  }
  try {
    const raw = window.localStorage.getItem(STORAGE_KEY)
    if (!raw) return DEFAULT_IGNORED_ERROR_CLASSES
    const parsed = JSON.parse(raw)
    if (Array.isArray(parsed)) {
      return normalizeIgnoredErrorClasses(parsed)
    }
  } catch {
    // Ignore storage read errors and fall back to defaults.
  }
  return DEFAULT_IGNORED_ERROR_CLASSES
}

export function useIgnoredErrorClasses() {
  const [selected, setSelected] = useState<IgnoredErrorClassKey[]>(() => readStoredIgnoredClasses())

  useEffect(() => {
    if (typeof window === "undefined") return
    const handleSync = (event: Event) => {
      const custom = event as CustomEvent<IgnoredErrorClassKey[]>
      if (Array.isArray(custom.detail)) {
        setSelected(normalizeIgnoredErrorClasses(custom.detail))
      } else {
        setSelected(readStoredIgnoredClasses())
      }
    }
    window.addEventListener(SYNC_EVENT, handleSync)
    return () => window.removeEventListener(SYNC_EVENT, handleSync)
  }, [])

  function updateSelected(next: IgnoredErrorClassKey[]) {
    const normalized = normalizeIgnoredErrorClasses(next)
    setSelected(normalized)
    if (typeof window !== "undefined") {
      try {
        window.localStorage.setItem(STORAGE_KEY, JSON.stringify(normalized))
      } catch {
        // Ignore storage write errors.
      }
      window.dispatchEvent(new CustomEvent(SYNC_EVENT, { detail: normalized }))
    }
  }

  function toggleClass(key: IgnoredErrorClassKey) {
    const has = selected.includes(key)
    const next = has ? selected.filter((item) => item !== key) : [...selected, key]
    updateSelected(next)
  }

  function resetDefaults() {
    updateSelected(DEFAULT_IGNORED_ERROR_CLASSES)
  }

  const queryValue = useMemo(() => serializeIgnoredErrorClasses(selected), [selected])

  return {
    selected,
    queryValue,
    toggleClass,
    resetDefaults,
    setSelected: updateSelected,
  }
}
