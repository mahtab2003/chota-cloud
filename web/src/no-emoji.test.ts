import { readdirSync, readFileSync, statSync } from 'node:fs'
import { dirname, join } from 'node:path'
import { fileURLToPath } from 'node:url'
import { describe, expect, it } from 'vitest'

// Guard (icon pass, 2026-12-04): UI chrome must use lucide-react
// icons — never emoji or pictographic glyphs, which render as
// inconsistent colour emoji on many platforms. This test scans
// every non-test source file under web/src (plus index.html) and
// fails if a banned character appears.
//
// Banned ranges (written as escapes so this file itself stays
// clean): pictographs/emoji (U+1F000–U+1FAFF), arrows
// (U+2190–U+21FF), misc technical incl. hourglass/pause
// (U+2300–U+23FF), geometric shapes (U+25A0–U+25FF), dingbats and
// misc symbols incl. star/gear/scales/envelope (U+2600–U+27BF),
// misc symbols & pictographs supplement (U+2B00–U+2BFF), the
// emoji variation selector (U+FE0F) and ‼/⁉ (U+203C/U+2049).
//
// NOT banned (legitimate typography in copy): — – · € § × … ' '
// " " and similar Latin-1 / general-punctuation characters.
//
// Exclusions: *.test.* files (fixtures may legitimately contain
// user-typed text; this guard file is one of them) and build
// output. If a future UI file genuinely needs user content with
// such characters, render it as data, not as a source literal.
const BANNED =
  /[\u{1F000}-\u{1FAFF}\u{2190}-\u{21FF}\u{2300}-\u{23FF}\u{25A0}-\u{25FF}\u{2600}-\u{27BF}\u{2B00}-\u{2BFF}\u{FE0F}\u{203C}\u{2049}]/u

const SRC = dirname(fileURLToPath(import.meta.url))

function collect(dir: string, acc: string[]): string[] {
  for (const name of readdirSync(dir)) {
    const p = join(dir, name)
    if (statSync(p).isDirectory()) collect(p, acc)
    else if (/\.(ts|tsx|css)$/.test(name) && !/\.test\.(ts|tsx)$/.test(name)) acc.push(p)
  }
  return acc
}

describe('no-emoji guard', () => {
  it('no emoji / pictographic glyphs in UI source', () => {
    const files = [...collect(SRC, []), join(SRC, '..', 'index.html')]
    const violations: string[] = []
    for (const file of files) {
      const lines = readFileSync(file, 'utf8').split('\n')
      lines.forEach((line, i) => {
        const m = line.match(BANNED)
        if (m) {
          violations.push(
            `${file.replace(`${SRC}/`, 'src/')}:${i + 1}: U+${m[0].codePointAt(0)!.toString(16).toUpperCase()} in: ${line.trim().slice(0, 80)}`,
          )
        }
      })
    }
    expect(violations).toEqual([])
  })
})
