import fs from 'node:fs'
import path from 'node:path'

const LOCAL_IMPORT_RE = /^(\s*)@import\s+(?:url\(\s*)?['"](\.\.?\/[^'"]+\.css)['"]\s*\)?\s*;\s*$/gm

/**
 * Recursively resolves local relative `@import './...'` / `@import '../...'` statements
 * so Vitest CSS invariant checks inspect the exact assembled stylesheet across layer files.
 */
export function readResolvedCss(entryPath: string, visited = new Set<string>()): string {
  const abs = path.resolve(entryPath)
  if (visited.has(abs)) return ''
  visited.add(abs)
  const raw = fs.readFileSync(abs, 'utf8')
  const dir = path.dirname(abs)
  return raw.replace(LOCAL_IMPORT_RE, (_match, _indent: string, rel: string) => {
    return readResolvedCss(path.resolve(dir, rel), visited)
  })
}
