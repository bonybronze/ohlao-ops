// Frontend architecture & layering guardrail (strict unidirectional DAG).
// Layers (bottom -> top):
//   lib/ -> components/ui/ -> entities/ -> features/<domain>/ -> components/shell/ -> app/ & src/
// Run via: node scripts/check-frontend-arch.mjs (or pnpm check:arch)

import fs from 'node:fs'
import path from 'node:path'
import { fileURLToPath } from 'node:url'

const __dirname = path.dirname(fileURLToPath(import.meta.url))
const FRONTEND_ROOT = path.resolve(__dirname, '../frontend')
const SCAN_DIRS = ['src', 'app', 'components', 'entities', 'features', 'hooks', 'lib']

const EXTENSIONS = ['', '.ts', '.tsx', '/index.ts', '/index.tsx']

// Zero legacy ratchets remain after Phase 2 relocation!
const ALLOWED_FEATURE_TO_LEGACY_MONITOR = new Set([])

const ALLOWED_APP_TO_APP_PEERS = new Set([])

const MAX_LEGACY_MONITOR_FILES = 0
const MAX_LEGACY_MODEL_PLAZA_FILES = 0
const MAX_LEGACY_HOOKS_FILES = 0

function walk(dir, out = []) {
  if (!fs.existsSync(dir)) return out
  for (const entry of fs.readdirSync(dir, { withFileTypes: true })) {
    const full = path.join(dir, entry.name)
    if (entry.isDirectory()) {
      if (entry.name === '__tests__' || entry.name === 'node_modules' || entry.name === 'dist' || entry.name === 'test') {
        continue
      }
      walk(full, out)
    } else if (/\.(ts|tsx)$/.test(entry.name) && !/\.test\.(ts|tsx)$/.test(entry.name)) {
      out.push(full)
    }
  }
  return out
}

function norm(p) {
  return path.relative(FRONTEND_ROOT, p).replace(/\\/g, '/')
}

function resolveImport(fromFile, spec) {
  let candidate
  if (spec.startsWith('@/')) {
    candidate = path.join(FRONTEND_ROOT, spec.slice(2))
  } else if (spec.startsWith('.')) {
    candidate = path.resolve(path.dirname(fromFile), spec)
  } else {
    return null
  }
  for (const ext of EXTENSIONS) {
    const full = candidate + ext
    if (fs.existsSync(full) && fs.statSync(full).isFile()) {
      return norm(full)
    }
  }
  return null
}

function extractImports(source) {
  const specs = new Set()
  const patterns = [
    /(?:^|[\s;])(?:import|export)\s+(?:type\s+)?(?:[\s\S]*?\s+from\s+)?['"]([^'"]+)['"]/g,
    /\bimport\(\s*['"]([^'"]+)['"]\s*\)/g,
  ]
  for (const re of patterns) {
    let m
    while ((m = re.exec(source)) !== null) {
      specs.add(m[1])
    }
  }
  return [...specs]
}

function classify(rel) {
  if (rel.startsWith('lib/')) return { layer: 'lib', domain: null }
  if (rel.startsWith('hooks/')) return { layer: 'hooks', domain: null }
  if (rel.startsWith('components/ui/')) return { layer: 'ui', domain: null }
  if (rel.startsWith('components/charts/')) return { layer: 'charts', domain: null }
  if (rel.startsWith('components/monitor/')) return { layer: 'legacy-monitor', domain: null }
  if (rel.startsWith('components/model-plaza/')) return { layer: 'legacy-model-plaza', domain: null }
  if (rel.startsWith('components/')) return { layer: 'shell', domain: null }
  if (rel.startsWith('entities/')) return { layer: 'entities', domain: rel.split('/')[1] || null }
  if (rel.startsWith('features/')) return { layer: 'features', domain: rel.split('/')[1] || null }
  if (rel.startsWith('app/')) return { layer: 'app', domain: null }
  if (rel.startsWith('src/')) return { layer: 'src', domain: null }
  return { layer: 'other', domain: null }
}

const files = SCAN_DIRS.flatMap((d) => walk(path.join(FRONTEND_ROOT, d)))
const graph = new Map()
const violations = []
let legacyMonitorCount = 0
let legacyModelPlazaCount = 0
let legacyHooksCount = 0

for (const abs of files) {
  const from = norm(abs)
  if (from.startsWith('components/monitor/')) legacyMonitorCount += 1
  if (from.startsWith('components/model-plaza/')) legacyModelPlazaCount += 1
  if (from.startsWith('hooks/')) legacyHooksCount += 1
  const src = fs.readFileSync(abs, 'utf8')
  const fromMeta = classify(from)
  const edges = []

  // Enforce Vite SPA hygiene: no dead Next.js "use client" directives.
  if (/^\s*['"]use client['"]\s*;?$/m.test(src)) {
    violations.push(`[use-client] ${from} contains dead Next.js "use client" directive`)
  }

  // Enforce typed API layer boundary: app/ route shells and components/ must not call apiFetch directly.
  if (
    ['app', 'ui', 'charts', 'shell'].includes(fromMeta.layer) &&
    /\bapiFetch\b/.test(src)
  ) {
    violations.push(`[api-boundary] ${from} calls apiFetch directly (route through features/<domain>/api.ts or lib/system-api.ts)`)
  }

  for (const spec of extractImports(src)) {
    const to = resolveImport(abs, spec)
    if (!to || to === from) continue
    edges.push(to)
    const toMeta = classify(to)
    const edge = `${from} -> ${to}`

    if (fromMeta.layer === 'lib' && toMeta.layer !== 'lib') {
      violations.push(`[lib-purity] ${edge} (lib/ may only import lib/)`)
    }
    if (fromMeta.layer === 'ui' && !['ui', 'lib', 'hooks'].includes(toMeta.layer)) {
      violations.push(`[ui-purity] ${edge} (components/ui/ may not import ${toMeta.layer})`)
    }
    if (fromMeta.layer === 'entities' && !['entities', 'ui', 'lib', 'hooks'].includes(toMeta.layer)) {
      violations.push(`[entities-purity] ${edge} (entities/ may not import ${toMeta.layer})`)
    }
    if (
      ['ui', 'charts', 'legacy-monitor', 'legacy-model-plaza', 'shell'].includes(fromMeta.layer) &&
      ['features', 'app', 'src'].includes(toMeta.layer)
    ) {
      violations.push(`[components-inversion] ${edge} (components/ may not import ${toMeta.layer})`)
    }
    if (fromMeta.layer === 'features') {
      if (['app', 'src'].includes(toMeta.layer)) {
        violations.push(`[feature-inversion] ${edge} (features/ may not import ${toMeta.layer})`)
      } else if (toMeta.layer === 'features' && fromMeta.domain !== toMeta.domain) {
        violations.push(`[cross-feature] ${edge} (${fromMeta.domain} -> ${toMeta.domain}; move shared logic to entities/ or compose in app/)`)
      } else if (toMeta.layer === 'legacy-monitor' && !ALLOWED_FEATURE_TO_LEGACY_MONITOR.has(edge)) {
        violations.push(`[feature-legacy-monitor] ${edge} (new dependency on legacy components/monitor/ forbidden)`)
      } else if (toMeta.layer === 'legacy-model-plaza') {
        violations.push(`[feature-legacy-model-plaza] ${edge} (components/model-plaza/ is retired)`)
      }
    }
    if (fromMeta.layer === 'app' && toMeta.layer === 'app' && !to.startsWith('app/providers/') && !ALLOWED_APP_TO_APP_PEERS.has(edge)) {
      violations.push(`[app-peer] ${edge} (extract shared view into features/ instead of app -> app import)`)
    }
  }
  graph.set(from, edges)
}

// Detect circular dependencies across all frontend production modules
const color = new Map() // 0=unvisited, 1=visiting, 2=done
const stack = []
const cycles = []

function dfs(node) {
  color.set(node, 1)
  stack.push(node)
  for (const next of graph.get(node) || []) {
    const c = color.get(next) || 0
    if (c === 1) {
      const idx = stack.indexOf(next)
      cycles.push([...stack.slice(idx), next].join(' -> '))
    } else if (c === 0) {
      dfs(next)
    }
  }
  stack.pop()
  color.set(node, 2)
}

for (const node of graph.keys()) {
  if ((color.get(node) || 0) === 0) dfs(node)
}

for (const cyc of cycles) {
  violations.push(`[cycle] ${cyc}`)
}

if (legacyMonitorCount > MAX_LEGACY_MONITOR_FILES) {
  violations.push(`[ratchet] components/monitor/ has ${legacyMonitorCount} files (max ${MAX_LEGACY_MONITOR_FILES})`)
}
if (legacyModelPlazaCount > MAX_LEGACY_MODEL_PLAZA_FILES) {
  violations.push(`[ratchet] components/model-plaza/ has ${legacyModelPlazaCount} files (max ${MAX_LEGACY_MODEL_PLAZA_FILES})`)
}
if (legacyHooksCount > MAX_LEGACY_HOOKS_FILES) {
  violations.push(`[ratchet] hooks/ has ${legacyHooksCount} files (max ${MAX_LEGACY_HOOKS_FILES}; place shared hooks in lib/use-*.ts)`)
}

if (violations.length > 0) {
  console.error(`Frontend architecture check failed (${violations.length} violation(s)):`)
  for (const v of violations) console.error(`  - ${v}`)
  process.exit(1)
}

console.log(
  `frontend arch ok (${files.length} files, 0 cycles, 0 inversions, 0 cross-feature imports, 0 app/components apiFetch, 0 "use client"; ratchets: monitor=${legacyMonitorCount}/${MAX_LEGACY_MONITOR_FILES}, model-plaza=${legacyModelPlazaCount}/${MAX_LEGACY_MODEL_PLAZA_FILES}, hooks=${legacyHooksCount}/${MAX_LEGACY_HOOKS_FILES})`,
)
