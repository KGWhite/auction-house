import { describe, expect, it } from 'vitest'
import { builtFiles, isOtherBuild } from './pwa'

const page = (js: string, css: string) =>
  `<head><link rel="icon" href="/favicon.svg" /><script type="module" crossorigin src="/assets/${js}"></script><link rel="stylesheet" crossorigin href="/assets/${css}"></head>`

describe('new version check', () => {
  const running = builtFiles(page('index-a.js', 'index-a.css'))

  it('reads only the hashed files', () => expect(running).toEqual(['/assets/index-a.css', '/assets/index-a.js']))
  it('notices a change to either file', () => {
    expect(isOtherBuild(running, page('index-a.js', 'index-a.css'))).toBe(false)
    expect(isOtherBuild(running, page('index-b.js', 'index-a.css'))).toBe(true)
    expect(isOtherBuild(running, page('index-a.js', 'index-b.css'))).toBe(true)
  })
  it('ignores pages that are no build of the app', () => {
    expect(isOtherBuild(running, '<html>Wi-Fi login</html>')).toBe(false)
    expect(isOtherBuild([], page('index-b.js', 'index-b.css'))).toBe(false) // dev server
  })
})
