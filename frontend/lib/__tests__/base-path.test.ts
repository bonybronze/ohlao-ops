import { afterEach, describe, expect, it } from 'vitest'
import { getAppBasePath, getRouterBasename, normalizeBasePath, withAppBase } from '@/lib/base-path'

describe('base-path runtime helper', () => {
  afterEach(() => {
    delete window.__OPS_BASE_PATH__
  })

  it('normalizes root, trailing slashes, and relative placeholders', () => {
    expect(normalizeBasePath('')).toBe('')
    expect(normalizeBasePath('/')).toBe('')
    expect(normalizeBasePath('./')).toBe('')
    expect(normalizeBasePath('ops/')).toBe('/ops')
    expect(normalizeBasePath('/ops///')).toBe('/ops')
    expect(normalizeBasePath('/monitor/sub/')).toBe('/monitor/sub')
  })

  it('reads runtime injected __OPS_BASE_PATH__ and builds router basename + asset URLs', () => {
    window.__OPS_BASE_PATH__ = '/ops/'
    expect(getAppBasePath()).toBe('/ops')
    expect(getRouterBasename()).toBe('/ops')
    expect(withAppBase('/api/version')).toBe('/ops/api/version')
    expect(withAppBase('assets/app.js')).toBe('/ops/assets/app.js')
    expect(withAppBase('https://example.com/health')).toBe('https://example.com/health')

    window.__OPS_BASE_PATH__ = '/'
    expect(getAppBasePath()).toBe('')
    expect(getRouterBasename()).toBeUndefined()
    expect(withAppBase('/api/version')).toBe('/api/version')
  })
})
