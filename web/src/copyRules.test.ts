import { expect, it } from 'vitest'
import { copyFindings, scriptTexts, templateTexts, vueTexts } from './copyRules'

// Every component and module of the app, as source text. Tests and their data are left
// out: they quote what a screen must not show, and their own messages are for the
// developer.
const sources = import.meta.glob<string>(
  ['./**/*.vue', './**/*.ts', '!./**/*.test.ts', '!./testdata/**'],
  { query: '?raw', import: 'default', eager: true },
)

// Covers: FR-UI-03
it('UI copy has no semicolon inside a sentence', () => {
  const names = Object.keys(sources)
  // The check must really see the files that hold copy, or an empty glob would pass.
  for (const name of [
    './components/SendDashboard.vue',
    './components/ContentEditor.vue',
    './api/problems.ts',
    './views/StatusView.vue',
  ]) {
    expect(names).toContain(name)
  }
  expect(names.some((name) => name.endsWith('.test.ts'))).toBe(false)

  const findings = Object.entries(sources).flatMap(([name, source]) =>
    copyFindings(name.endsWith('.vue') ? vueTexts(source) : scriptTexts(source)).map(
      (finding) => `${name}:${finding}`,
    ),
  )
  expect(findings).toEqual([])
})

// Covers: FR-UI-03
it('copy check finds a semicolon in text, attributes, strings and separators', () => {
  const component = [
    '<template>',
    '  <p>Değişikliğiniz kaydedilmedi; işaretli yerleri düzeltin.</p>',
    '  <UiField hint="Adıyla değişir; adı yoksa kalkar." />',
    "  <p :title=\"ok ? 'Gönderildi.' : 'Gönderilmedi; yeniden deneyin.'\">{{ parts.join('; ') }}</p>",
    '  <!-- A comment may say kişi; onay. -->',
    '  <p>Gönderildi. Sağlayıcı kabul etti&nbsp; ve kayıt tutuldu.</p>',
    '</template>',
    '<script setup lang="ts">',
    "const sent = 'Henüz gönderilmedi; sırada.'",
    'const line = `${n} kişi; onay anında ${m} kişi.`',
    '// A comment may say kişi; onay.',
    "const english = 'a; b'",
    'type Pair = { tone: string; text: string }',
    "const gsm = '0123456789:;<=>?Ç'",
    'const re = /["\']/g',
    "const after = 'İzinli kişi.'",
    '</script>',
  ].join('\n')
  expect(copyFindings(vueTexts(component))).toEqual([
    '2: Değişikliğiniz kaydedilmedi; işaretli yerleri düzeltin.',
    '3: Adıyla değişir; adı yoksa kalkar.',
    '4: Gönderilmedi; yeniden deneyin.',
    '4: ;',
    '9: Henüz gönderilmedi; sırada.',
    '10: kişi; onay anında',
  ])
  // A template expression and a module are read the same way.
  expect(
    copyFindings(templateTexts("<p>{{ a ? 'Kaydedildi.' : 'Kaydedilmedi; bakın.' }}</p>")),
  ).toEqual(['1: Kaydedilmedi; bakın.'])
  expect(copyFindings(scriptTexts('const x = 1 / 2\nconst y = "Sırada; bekliyor."'))).toEqual([
    '2: Sırada; bekliyor.',
  ])
})
