import { expect, it } from 'vitest'
import vectors from '../testdata/limits_vectors.json'
import nameVectors from '../testdata/name_vectors.json'
import type { RenderContext } from '../api/campaigns'
import { countSMS, dropName, worstLength, worstSMS, type SMSParts } from './useLimits'

// The same vectors as the backend's TestSMSSegments_MatchSharedLimitVectors and
// TestSMSSegments_CountTheWorstCaseRenderLikeTheScreen (FR-CNT-10).

// Covers: FR-CNT-10
it('counter matches shared limit vectors', () => {
  for (const c of vectors.sms) {
    const text = (c.text ?? '') + (c.pieces ?? []).map((p) => p.text.repeat(p.times)).join('')
    const want: SMSParts = {
      encoding: c.encoding as SMSParts['encoding'],
      units: c.units,
      parts: c.parts,
    }
    expect(countSMS(text), c.name).toEqual(want)
  }
  const base: RenderContext = vectors.screen.render_context
  for (const c of vectors.screen.cases) {
    const rc = { ...base, longest_name: c.longest_name }
    expect(worstLength('sms.body', c.copy, rc), c.name).toBe(c.length)
    expect(worstSMS(c.copy, rc), c.name).toEqual({
      encoding: c.encoding,
      units: c.units,
      parts: c.parts,
    })
  }
})

// The same vectors as the backend's TestRenderName_DropsTheAddressWithoutAName (D-23).
// Covers: FR-CNT-05
it('screen drops the address without a name like the backend', () => {
  for (const c of nameVectors.cases) {
    expect(dropName(c.text), c.name).toBe(c.nameless)
  }
})
