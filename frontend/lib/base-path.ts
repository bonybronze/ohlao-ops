declare global {
  interface Window {
    __OPS_BASE_PATH__?: string
  }
}

export function normalizeBasePath(raw?: string | null): string {
  const trimmed = (raw ?? "").trim()
  if (!trimmed || trimmed === "/" || trimmed === "." || trimmed === "./" || trimmed === "/.") {
    return ""
  }
  const withLeading = trimmed.startsWith("/") ? trimmed : `/${trimmed}`
  const withoutTrailing = withLeading.replace(/\/+$/, "")
  return withoutTrailing === "/" ? "" : withoutTrailing
}

export function getAppBasePath(): string {
  if (typeof window !== "undefined" && typeof window.__OPS_BASE_PATH__ === "string") {
    return normalizeBasePath(window.__OPS_BASE_PATH__)
  }
  const viteBase = import.meta.env?.BASE_URL
  if (typeof viteBase === "string") {
    const normalized = normalizeBasePath(viteBase)
    if (normalized) return normalized
  }
  if (typeof import.meta !== "undefined" && typeof import.meta.url === "string") {
    try {
      const url = new URL(import.meta.url)
      const assetsIdx = url.pathname.indexOf("/assets/")
      if (assetsIdx > 0) {
        return normalizeBasePath(url.pathname.slice(0, assetsIdx))
      }
    } catch {
      // Ignore invalid or non-HTTP module URLs in tests.
    }
  }
  return ""
}

export function getRouterBasename(): string | undefined {
  return getAppBasePath() || undefined
}

export function withAppBase(path: string): string {
  if (path.startsWith("http://") || path.startsWith("https://")) {
    return path
  }
  const base = getAppBasePath()
  const normalizedPath = path.startsWith("/") ? path : `/${path}`
  return `${base}${normalizedPath}`
}
