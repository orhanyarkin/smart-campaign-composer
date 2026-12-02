import { expect, it } from 'vitest'
import shared from '../testdata/problem_codes.json'
import {
  EDIT_PROBLEM_SENTENCES,
  editProblemSentence,
  PROBLEM_SENTENCES,
  problemSentence,
  problemSentences,
} from './problems'

// The backend's TestProblemCodes_MatchTheListTheWebAppWordsForTheMarketer checks the same
// file against content.Codes, so a new check fails until it has a sentence here (D-21).
// Covers: FR-CNT-09
it('every content problem code has a sentence written for the marketer', () => {
  expect(Object.keys(PROBLEM_SENTENCES).sort()).toEqual([...shared.codes].sort())
  for (const code of shared.codes) {
    for (const field of ['sms.body', 'email.subject', 'email.body']) {
      const sentence = problemSentence({ field, code, message: 'the note for the model' })
      // A finished sentence, in the marketer's words, never the note for the model.
      expect(sentence, code).toMatch(/^[A-ZÇĞİÖŞÜ"'].*\.$/u)
      expect(sentence, code).not.toContain('the note for the model')
      for (const word of ['{{', 'GSM', 'Unicode', 'birim', 'parça', 'model', 'JSON']) {
        expect(sentence, `${code}: ${word}`).not.toContain(word)
      }
    }
  }
  // A code the screen does not know yet still gives a sentence, not the note.
  expect(problemSentence({ field: 'sms.body', code: 'new_rule', message: 'x' })).toBe(
    'SMS bir kurala uymuyordu.',
  )
  // The same problem twice is said once.
  const p = { field: 'sms.body', code: 'too_long', message: 'x' }
  expect(problemSentences([p, p])).toEqual(['SMS 160 karakteri aşıyordu.'])
})

// Covers: FR-CNT-11
it('every content problem code has a present-tense sentence for the marketer’s edit', () => {
  expect(Object.keys(EDIT_PROBLEM_SENTENCES).sort()).toEqual([...shared.codes].sort())
  for (const code of shared.codes) {
    for (const field of ['sms.body', 'email.subject', 'email.body']) {
      const sentence = editProblemSentence({ field, code, message: 'the note for the model' })
      expect(sentence, code).toMatch(/^[A-ZÇĞİÖŞÜ"'].*\.$/u)
      expect(sentence, code).not.toContain('the note for the model')
      // About the text in the field now, not about an answer that was rejected.
      expect(sentence, code).not.toMatch(/yordu\b|mıştı\b|mişti\b|muştu\b|müştü\b/u)
      for (const word of ['GSM', 'Unicode', 'birim', 'parça', 'model', 'JSON']) {
        expect(sentence, `${code}: ${word}`).not.toContain(word)
      }
    }
  }
  expect(editProblemSentence({ field: 'sms.body', code: 'too_long', message: 'x' })).toBe(
    'SMS en uzun isimle 160 karakteri aşıyor.',
  )
  // The subject takes no {{campaign_url}} either, so it is never told to write one.
  expect(editProblemSentence({ field: 'email.subject', code: 'raw_link', message: 'x' })).toBe(
    'E-posta konusu bir bağlantı ya da adres içeriyor. Adresi konudan silin. Kampanya bağlantısını yalnızca metne ekleyebilirsiniz.',
  )
  expect(editProblemSentence({ field: 'email.body', code: 'raw_link', message: 'x' })).toBe(
    'E-posta metni bir bağlantı ya da adres içeriyor. Onun yerine {{campaign_url}} yazın.',
  )
})
